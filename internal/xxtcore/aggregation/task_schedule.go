package aggregation

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var taskScheduleTimePattern = regexp.MustCompile(`\d{4}[-/]\d{1,2}[-/]\d{1,2}(?:\s+|T)\d{1,2}:\d{2}(?::\d{2})?(?:\s*[+-]\d{2}:?\d{2})?`)
var taskScheduleLabelPattern = regexp.MustCompile(`(开始时间|截止时间)\s*[:：]?\s*(?:(\d{4})\s*[-/年]\s*)?(\d{1,2})\s*[-/月]\s*(\d{1,2})\s*日?\s*(\d{1,2})\s*[:时]\s*(\d{1,2})(?:\s*[:分]\s*(\d{1,2}))?`)
var taskRemainPattern = regexp.MustCompile(`(\d+)\s*(天|小时|分钟|秒)`)

func mergeTaskScheduleParams(params map[string]string, item, content *goquery.Selection) {
	for _, key := range []string{"startAt", "startTime", "beginTime", "begintime", "endAt", "endTime", "deadline", "endtime"} {
		for _, selection := range []*goquery.Selection{item, content} {
			if value, ok := selection.Attr(key); ok && strings.TrimSpace(value) != "" {
				params[key] = strings.TrimSpace(value)
			}
			for _, attr := range taskScheduleAttributes(key) {
				if value, ok := selection.Attr(attr); ok && strings.TrimSpace(value) != "" {
					params[key] = strings.TrimSpace(value)
				}
			}
		}
	}
	times := taskScheduleTimePattern.FindAllString(strings.TrimSpace(content.Text()), -1)
	if len(times) > 0 && params["startAt"] == "" && params["startTime"] == "" {
		params["startAt"] = times[0]
	}
	if len(times) > 1 && params["endAt"] == "" && params["endTime"] == "" && params["deadline"] == "" {
		params["endAt"] = times[1]
	}
	if rawURL := params["dotaskurl"]; rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			for key, values := range parsed.Query() {
				if len(values) > 0 && params[key] == "" {
					params[key] = values[0]
				}
			}
		}
	}
}

func taskScheduleAttributes(key string) []string {
	kebab := strings.NewReplacer("At", "-at", "Time", "-time").Replace(key)
	return []string{"data-" + key, "data-" + strings.ToLower(key), "data-" + strings.ToLower(kebab)}
}

func PopulateWorkScheduleContext(ctx context.Context, cache *xuexitongApi.Session, work *Work) error {
	html, err := cache.FetchTaskScheduleHTMLContext(ctx, "work", work.TaskRefId, work.MsgId, work.CourseId, work.UserId, work.ClazzId, work.EncTask)
	if err != nil {
		return err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return err
	}
	work.CanSubmit = parseWorkSubmissionAvailability(doc)
	work.OpenAt, work.EndAt = populateTaskScheduleParams(work.Params, html, work.RemainTime, time.Now())
	return nil
}

func parseWorkSubmissionAvailability(doc *goquery.Document) *bool {
	var available *bool
	doc.Find("input[onclick],button[onclick],a[onclick],span[onclick]").Each(func(_ int, element *goquery.Selection) {
		action, _ := element.Attr("onclick")
		function := strings.TrimSpace(strings.SplitN(action, "(", 2)[0])
		switch function {
		case "jump":
			_, disabled := element.Attr("disabled")
			value := !disabled
			if value || available == nil {
				available = &value
			}
		case "look":
			if available == nil {
				value := false
				available = &value
			}
		}
	})
	return available
}

func PopulateExamScheduleContext(ctx context.Context, cache *xuexitongApi.Session, exam *Exam) error {
	html, err := cache.FetchTaskScheduleHTMLContext(ctx, "exam", exam.TaskRefId, exam.MsgId, exam.CourseId, exam.UserId, exam.ClazzId, exam.EncTask)
	if err != nil {
		return err
	}
	exam.OpenAt, exam.EndAt = populateTaskScheduleParams(exam.Params, html, exam.RemainTime, time.Now())
	return nil
}

func populateTaskScheduleParams(params map[string]string, html, remain string, now time.Time) (int64, int64) {
	start, end := parseTaskScheduleHTML(html, remain, now)
	var startMillis, endMillis int64
	if start != nil {
		startMillis = start.UnixMilli()
		params["startTime"] = strconv.FormatInt(startMillis, 10)
	}
	if end != nil {
		endMillis = end.UnixMilli()
		params["endTime"] = strconv.FormatInt(endMillis, 10)
	}
	return startMillis, endMillis
}

func parseTaskScheduleHTML(html, remain string, now time.Time) (*time.Time, *time.Time) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, nil
	}
	var labels strings.Builder
	doc.Find("[aria-label], h4, p").Each(func(_ int, selection *goquery.Selection) {
		if value, ok := selection.Attr("aria-label"); ok {
			labels.WriteString(value)
			labels.WriteByte('\n')
		}
		labels.WriteString(selection.Text())
		labels.WriteByte('\n')
	})
	var startParts, endParts []string
	for _, match := range taskScheduleLabelPattern.FindAllStringSubmatch(labels.String(), -1) {
		if match[1] == "开始时间" && startParts == nil {
			startParts = match
		}
		if match[1] == "截止时间" && endParts == nil {
			endParts = match
		}
	}
	end := scheduleTime(endParts, scheduleEndYear(endParts, remain, now), now.Location())
	startYear := now.Year()
	if end != nil {
		startYear = end.Year()
	}
	start := scheduleTime(startParts, startYear, now.Location())
	if start != nil && end != nil && start.After(*end) && startParts[2] == "" {
		adjusted := start.AddDate(-1, 0, 0)
		start = &adjusted
	}
	return start, end
}

func scheduleEndYear(parts []string, remain string, now time.Time) int {
	if len(parts) == 8 && parts[2] != "" {
		return atoi(parts[2])
	}
	target, ok := remainingTarget(remain, now)
	if !ok || len(parts) != 8 {
		return now.Year()
	}
	bestYear := now.Year()
	bestDistance := time.Duration(1<<63 - 1)
	for year := now.Year() - 1; year <= now.Year()+2; year++ {
		candidate := scheduleTime(parts, year, now.Location())
		if candidate == nil {
			continue
		}
		distance := candidate.Sub(target)
		if distance < 0 {
			distance = -distance
		}
		if distance < bestDistance {
			bestYear, bestDistance = year, distance
		}
	}
	return bestYear
}

func scheduleTime(parts []string, fallbackYear int, location *time.Location) *time.Time {
	if len(parts) != 8 {
		return nil
	}
	year := fallbackYear
	if parts[2] != "" {
		year = atoi(parts[2])
	}
	value := time.Date(year, time.Month(atoi(parts[3])), atoi(parts[4]), atoi(parts[5]), atoi(parts[6]), atoi(parts[7]), 0, location)
	return &value
}

func remainingTarget(value string, now time.Time) (time.Time, bool) {
	var duration time.Duration
	for _, match := range taskRemainPattern.FindAllStringSubmatch(value, -1) {
		amount := time.Duration(atoi(match[1]))
		switch match[2] {
		case "天":
			duration += amount * 24 * time.Hour
		case "小时":
			duration += amount * time.Hour
		case "分钟":
			duration += amount * time.Minute
		case "秒":
			duration += amount * time.Second
		}
	}
	return now.Add(duration), duration > 0
}

func atoi(value string) int {
	number, _ := strconv.Atoi(value)
	return number
}
