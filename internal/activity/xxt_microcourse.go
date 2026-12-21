package activity

import (
	"context"
	"encoding/json"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"golang.org/x/net/html"
)

const maxMicroCourseResponseBytes = 512 << 10

type microCoursePoint struct {
	CardIndex   int
	CourseID    string
	ClassID     string
	KnowledgeID int
	Cpi         string
	JobID       string
	Jtoken      string
	Title       string
	ViewURL     string
	IsJob       bool
}

type microCourseJobPayload struct {
	Status *bool  `json:"status"`
	Msg    string `json:"msg"`
}

type microCourseIframe struct {
	Data    map[string]any
	Other   map[string]string
	HasData bool
}

func (activity *XXTActivity) scanMicroCourseUnits(ctx context.Context, session *workerSession, course *aggregation.Course, knowledge aggregation.KnowledgeItem, cards []aggregation.Card, classID int, courseID int) ([]taskUnit, bool, map[string]struct{}) {
	units := make([]taskUnit, 0)
	unresolved := map[string]struct{}{}
	for cardIndex, card := range cards {
		if err := ctx.Err(); err != nil {
			return units, false, unresolved
		}
		microCourse, ok, err := parseMicroCoursePoint(cardIndex, card, courseID, classID, course.Cpi)
		if err != nil {
			activity.logCourse(course, fmt.Sprintf("[%s %s] 微课任务点解析失败 parse_error: %s", knowledge.Label, knowledge.Name, err.Error()))
			addScanIssue(unresolved, scanIssueKey(course, 0, "parse_error", card.KnowledgeID, cardIndex))
			continue
		}
		if !ok || !microCourse.IsJob {
			continue
		}
		selectedPoint := microCourse
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, "microcourse", selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,
			Kind:           "微课",
			Title:          selectedPoint.Title,
		}
		units = append(units, taskUnit{
			Key:  buildTaskKey("microcourse", course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.JobID, selectedPoint.Title),
			Meta: meta,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runMicroCourseTask(ctx, worker, meta, selectedPoint)
			},
		})
	}
	return units, false, unresolved
}

func parseMicroCoursePoint(cardIndex int, card aggregation.Card, courseID int, classID int, cpi int) (microCoursePoint, bool, error) {
	points, err := parseMicroCourseIframeData(card.Description)
	if err != nil {
		return microCoursePoint{}, false, err
	}
	for _, point := range points {
		module := point.Other["module"]
		if module != "insertmicroCourse" || !point.HasData {
			continue
		}
		microCourse := microCoursePoint{
			CardIndex:   cardIndex,
			CourseID:    strconv.Itoa(courseID),
			ClassID:     strconv.Itoa(classID),
			KnowledgeID: card.KnowledgeID,
			Cpi:         strconv.Itoa(cpi),
		}
		if title, ok := point.Data["title"].(string); ok {
			microCourse.Title = strings.TrimSpace(title)
		}
		if viewURL, ok := point.Data["url"].(string); ok {
			microCourse.ViewURL = strings.TrimSpace(viewURL)
		}
		if jobID, ok := microCourseString(point.Data["jobid"]); ok {
			microCourse.JobID = jobID
		} else if jobID, ok := microCourseString(point.Data["_jobid"]); ok {
			microCourse.JobID = jobID
		}
		if isJob, ok := point.Data["job"].(bool); ok {
			microCourse.IsJob = isJob
		} else if isJob, ok := microCourseBoolString(point.Data["job"]); ok {
			microCourse.IsJob = isJob
		}
		if microCourse.JobID == "" {
			return microCoursePoint{}, false, fmt.Errorf("缺少 jobid")
		}
		return microCourse, true, nil
	}
	return microCoursePoint{}, false, nil
}

func (activity *XXTActivity) runMicroCourseTask(ctx context.Context, session *workerSession, meta taskMeta, microCourse microCoursePoint) error {
	card, _, err := pageMobileChapterCardAction(ctx, session.remoteSession, coursepkg.AtoiOrZero(microCourse.ClassID), coursepkg.AtoiOrZero(microCourse.CourseID), microCourse.KnowledgeID, microCourse.CardIndex, coursepkg.AtoiOrZero(microCourse.Cpi))
	if err != nil {
		activity.log(activity.taskPrefix(meta) + " 任务点预检失败: " + err.Error())
		return err
	}
	refreshed, ok, err := fillMicroCourseFromCard(microCourse, card)
	if err != nil {
		activity.log(activity.taskPrefix(meta) + " 微课任务点预检失败: " + err.Error())
		return err
	}
	if !ok || !refreshed.IsJob {
		activity.log(activity.taskPrefix(meta) + " 该微课非任务点或已完成，已自动跳过")
		return nil
	}
	progressResponseBody, execErr := submitMicroCourse(ctx, session.remoteSession, refreshed)
	payload, parseErr := decodeMicroCourseJobPayload(progressResponseBody)
	if execErr != nil {
		activity.log(activity.taskPrefix(meta) + " 微课任务点学习提交失败: " + execErr.Error())
		return execErr
	}
	if parseErr != nil {
		activity.log(activity.taskPrefix(meta) + " 微课任务点学习提交异常: 响应解析失败")
		return parseErr
	}
	if payload.Status == nil || !*payload.Status {
		activity.log(activity.taskPrefix(meta) + " 微课任务点学习提交异常: " + microCourseJobSummary(payload))
		return fmt.Errorf("微课任务点学习提交失败")
	}
	activity.log(activity.taskPrefix(meta) + " 微课任务点状态: " + microCourseJobSummary(payload))
	return nil
}

func fillMicroCourseFromCard(microCourse microCoursePoint, card any) (microCoursePoint, bool, error) {
	attachmentMap, ok := card.(map[string]any)
	if !ok {
		return microCoursePoint{}, false, fmt.Errorf("无法解析微课附件")
	}
	attachments, ok := attachmentMap["attachments"].([]any)
	if !ok {
		return microCoursePoint{}, false, fmt.Errorf("微课附件结构异常")
	}
	for _, item := range attachments {
		att, ok := item.(map[string]any)
		if !ok {
			continue
		}
		property, ok := att["property"].(map[string]any)
		if !ok {
			continue
		}
		module, _ := property["module"].(string)
		if module != "insertmicroCourse" {
			continue
		}
		jobID, _ := microCourseString(att["jobid"])
		if jobID == "" {
			jobID, _ = microCourseString(property["jobid"])
		}
		if microCourse.JobID != "" && jobID != "" && microCourse.JobID != jobID {
			continue
		}
		microCourse.JobID = jobID
		if jtoken, ok := att["jtoken"].(string); ok {
			microCourse.Jtoken = strings.TrimSpace(jtoken)
		}
		if title, ok := property["title"].(string); ok && strings.TrimSpace(title) != "" {
			microCourse.Title = strings.TrimSpace(title)
		}
		if viewURL, ok := property["url"].(string); ok && strings.TrimSpace(viewURL) != "" {
			microCourse.ViewURL = strings.TrimSpace(viewURL)
		}
		if isJob, ok := att["job"].(bool); ok {
			microCourse.IsJob = isJob
		}
		return microCourse, true, nil
	}
	return microCourse, false, nil
}

func parseMicroCourseIframeData(htmlString string) ([]microCourseIframe, error) {
	node, err := html.Parse(strings.NewReader(htmlString))
	if err != nil {
		return nil, err
	}
	var iframes []microCourseIframe
	var traverse func(*html.Node)
	traverse = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "iframe" {
			item := microCourseIframe{
				Data:  make(map[string]any),
				Other: make(map[string]string),
			}
			for _, attr := range n.Attr {
				if attr.Key == "data" && strings.TrimSpace(attr.Val) != "" {
					item.HasData = true
					cleaned := strings.ReplaceAll(attr.Val, "&quot;", "\"")
					cleaned = regexp.MustCompile(`\s+`).ReplaceAllString(cleaned, "")
					_ = json.Unmarshal([]byte(cleaned), &item.Data)
					continue
				}
				item.Other[attr.Key] = attr.Val
			}
			iframes = append(iframes, item)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			traverse(child)
		}
	}
	traverse(node)
	return iframes, nil
}

func submitMicroCourse(ctx context.Context, remoteSession *xuexitongApi.Session, microCourse microCoursePoint) (string, error) {
	params := url.Values{}
	params.Set("jobid", microCourse.JobID)
	params.Set("knowledgeid", strconv.Itoa(microCourse.KnowledgeID))
	params.Set("courseid", microCourse.CourseID)
	params.Set("clazzid", microCourse.ClassID)
	params.Set("jtoken", microCourse.Jtoken)
	params.Set("checkMicroTopic", "true")
	params.Set("microTopicId", "undefined")
	callback := "jQuery_" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	params.Set("jsoncallback", callback)
	params.Set("_", strconv.FormatInt(time.Now().UnixMilli(), 10))
	urlStr := "https://mooc1.chaoxing.com/ananas/job/microCourse?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return "", err
	}
	req.Header.Add("User-Agent", "Mozilla/5.0")
	req.Header.Add("Accept", "*/*")
	req.Header.Add("Host", "mooc1.chaoxing.com")
	req.Header.Add("Connection", "keep-alive")
	if microCourse.ViewURL != "" {
		req.Header.Add("Referer", microCourse.ViewURL)
	}
	for _, cookie := range remoteSession.GetCookies() {
		req.AddCookie(cookie)
	}

	client := &http.Client{Transport: newMicroCourseTransport(remoteSession), Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status code: %d", res.StatusCode)
	}
	body, err := readMicroCourseResponseBody(res.Body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func decodeMicroCourseJobPayload(text string) (microCourseJobPayload, error) {
	payloadText := strings.TrimSpace(text)
	start := strings.Index(payloadText, "(")
	end := strings.LastIndex(payloadText, ")")
	if start >= 0 && end > start {
		payloadText = payloadText[start+1 : end]
	}
	var payload microCourseJobPayload
	if err := json.Unmarshal([]byte(payloadText), &payload); err != nil {
		return microCourseJobPayload{}, err
	}
	return payload, nil
}

func microCourseJobSummary(payload microCourseJobPayload) string {
	if strings.TrimSpace(payload.Msg) != "" {
		return strings.TrimSpace(payload.Msg)
	}
	if payload.Status != nil && *payload.Status {
		return "成功"
	}
	return "失败"
}

func microCourseString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		text := strings.TrimSpace(v)
		return text, text != ""
	case float64:
		return strconv.FormatInt(int64(v), 10), true
	default:
		return "", false
	}
}

func microCourseBoolString(value any) (bool, bool) {
	text, ok := value.(string)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}

func readMicroCourseResponseBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxMicroCourseResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMicroCourseResponseBytes {
		return nil, fmt.Errorf("微课响应过大")
	}
	return data, nil
}

func newMicroCourseTransport(_ *xuexitongApi.Session) *http.Transport {
	return http.DefaultTransport.(*http.Transport).Clone()
}
