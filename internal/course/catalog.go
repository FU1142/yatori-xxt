package course

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"net/url"
	"strconv"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var fetchJoinedCourseCatalog = pullJoinedCourseCatalogContext

var fetchCourseList = func(ctx context.Context, cache *xxtapi.Session) (string, error) {
	return cache.FetchCourseListContext(ctx, 1, nil)
}

var fetchCourseCompletionStatus = func(ctx context.Context, cache *xxtapi.Session, courseListData string) (string, error) {
	return cache.FetchCourseStatusContext(ctx, courseListData, 0, nil)
}

func ListCoursesContext(ctx context.Context, cache *xxtapi.Session) ([]aggregation.Course, error) {
	result, err := ListCoursesResultContext(ctx, cache)
	if err != nil {
		return nil, err
	}
	return result.Courses, nil
}

func ListCoursesResultContext(ctx context.Context, cache *xxtapi.Session) (CatalogResult, error) {
	if cache == nil {
		return CatalogResult{}, errors.New("学习通课程缓存为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	status := CatalogSourceStatus{Joined: "failed"}
	joined, joinedErr := fetchJoinedCourseCatalog(ctx, cache)
	if joinedErr != nil {
		return CatalogResult{}, joinedErr
	}
	status.Joined = "ok"
	return CatalogResult{Courses: joined, SourceStatus: status}, nil
}

func pullJoinedCourseCatalogContext(ctx context.Context, cache *xxtapi.Session) ([]aggregation.Course, error) {
	body, err := fetchCourseList(ctx, cache)
	if err != nil {
		return nil, mapCourseCatalogError(err)
	}

	var payload courseCatalogPayload
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("解析普通课程失败: %w", err)
	}
	if !courseCatalogResultOK(payload.Result) {
		message := strings.TrimSpace(payload.Msg)
		if message == "" {
			message = "学习通未返回课程数据"
		}
		return nil, fmt.Errorf("拉取普通课程失败: %s", message)
	}

	courses, userID := parseCourseCatalog(payload.ChannelList)
	if userID != "" {
		cache.UserID = userID
	}
	fillCourseCompletionStatus(ctx, cache, courses)
	return courses, nil
}

func fillCourseCompletionStatus(ctx context.Context, cache *xxtapi.Session, courses []aggregation.Course) {
	if len(courses) == 0 {
		return
	}
	query := strings.Builder{}
	for index, item := range courses {
		if index > 0 {
			query.WriteByte(',')
		}
		query.WriteString(item.Key)
		query.WriteByte('_')
		query.WriteString(strconv.Itoa(item.Cpi))
	}
	body, err := fetchCourseCompletionStatus(ctx, cache, query.String())
	if err != nil {
		return
	}
	var payload struct {
		JobArray []struct {
			ClassID        any `json:"clazzId"`
			JobFinishCount any `json:"jobFinishCount"`
			JobCount       any `json:"jobCount"`
			JobRate        any `json:"jobRate"`
		} `json:"jobArray"`
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&payload) != nil {
		return
	}
	byClassID := make(map[string]int, len(courses))
	for index := range courses {
		byClassID[courses[index].Key] = index
	}
	for _, status := range payload.JobArray {
		index, ok := byClassID[strconv.Itoa(numberValue(status.ClassID))]
		if !ok {
			continue
		}
		courses[index].JobFinishCount = numberValue(status.JobFinishCount)
		courses[index].JobCount = numberValue(status.JobCount)
		courses[index].JobRate = floatValue(status.JobRate)
	}
}

func mapCourseCatalogError(err error) error {
	var remoteErr *xxtapi.RemoteError
	if !errors.As(err, &remoteErr) {
		return err
	}
	if remoteErr.StatusCode != 202 && !strings.Contains(strings.ToLower(remoteErr.BodySummary), "invalid_verify") {
		return err
	}
	return fmt.Errorf("%w: HTTP %d Content-Type=%q 响应: %s", xxt.ErrRiskControl, remoteErr.StatusCode, remoteErr.ContentType, remoteErr.BodySummary)
}

type courseCatalogPayload struct {
	Result      any                    `json:"result"`
	Msg         string                 `json:"msg"`
	ChannelList []courseCatalogChannel `json:"channelList"`
}

type courseCatalogChannel struct {
	Cpi     any `json:"cpi"`
	Content struct {
		ChatID    string `json:"chatid"`
		IsStart   any    `json:"isstart"`
		State     any    `json:"state"`
		BeginDate string `json:"beginDate"`
		EndDate   string `json:"endDate"`
		ID        any    `json:"id"`
		Name      string `json:"name"`
		Course    struct {
			Data []courseCatalogData `json:"data"`
		} `json:"course"`
	} `json:"content"`
}

type courseCatalogData struct {
	ID              any    `json:"id"`
	Teacher         string `json:"teacherfactor"`
	CourseSquareURL string `json:"courseSquareUrl"`
	ImageURL        string `json:"imageurl"`
	Name            string `json:"name"`
	BeginDate       string `json:"beginDate"`
	EndDate         string `json:"endDate"`
}

func parseCourseCatalog(channels []courseCatalogChannel) ([]aggregation.Course, string) {
	courses := make([]aggregation.Course, 0, len(channels))
	seen := make(map[string]struct{}, len(channels))
	lastUserID := ""
	for _, channel := range channels {
		for _, data := range channel.Content.Course.Data {
			course, userID, ok := parseCourseCatalogItem(channel, data)
			if !ok {
				continue
			}
			if userID != "" {
				lastUserID = userID
			}
			if _, exists := seen[course.Key]; exists {
				continue
			}
			seen[course.Key] = struct{}{}
			courses = append(courses, course)
		}
	}
	return courses, lastUserID
}

func parseCourseCatalogItem(channel courseCatalogChannel, data courseCatalogData) (aggregation.Course, string, bool) {
	classID := strconv.Itoa(numberValue(channel.Content.ID))
	courseID := strconv.Itoa(numberValue(data.ID))
	userID := ""
	if squareURL := strings.TrimSpace(data.CourseSquareURL); squareURL != "" {
		if parsed, err := url.Parse(squareURL); err == nil {
			query := parsed.Query()
			classID = aggregation.FirstNonEmpty(query.Get("classId"), query.Get("clazzId"), classID)
			courseID = aggregation.FirstNonEmpty(query.Get("courseId"), query.Get("courseid"), courseID)
			userID = aggregation.FirstNonEmpty(query.Get("userId"), query.Get("userid"))
		}
	}
	if classID == "" || classID == "0" || courseID == "" || courseID == "0" {
		return aggregation.Course{}, "", false
	}
	return aggregation.Course{
		Cpi:           numberValue(channel.Cpi),
		Key:           classID,
		CourseID:      courseID,
		ChatID:        channel.Content.ChatID,
		CourseTeacher: data.Teacher,
		CourseName:    data.Name,
		CourseImage:   data.ImageURL,
		CourseDataID:  numberValue(data.ID),
		ContentID:     numberValue(channel.Content.ID),
		IsStart:       boolValue(channel.Content.IsStart),
		State:         numberValue(channel.Content.State),
		BeginDate:     aggregation.FirstNonEmpty(data.BeginDate, channel.Content.BeginDate),
		EndDate:       aggregation.FirstNonEmpty(data.EndDate, channel.Content.EndDate),
	}, userID, true
}

func courseCatalogResultOK(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case json.Number:
		return value != "0" && value != ""
	case float64:
		return value != 0
	case string:
		value = strings.TrimSpace(strings.ToLower(value))
		return value != "" && value != "0" && value != "false"
	default:
		return false
	}
}

func numberValue(value any) int {
	switch value := value.(type) {
	case json.Number:
		parsed, _ := strconv.Atoi(value.String())
		return parsed
	case float64:
		return int(value)
	case float32:
		return int(value)
	case int:
		return value
	case int64:
		return int(value)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(value))
		return parsed
	default:
		return 0
	}
}

func floatValue(value any) float64 {
	switch value := value.(type) {
	case json.Number:
		parsed, _ := strconv.ParseFloat(value.String(), 64)
		return parsed
	case float64:
		return value
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return parsed
	default:
		return 0
	}
}

func boolValue(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case json.Number:
		return value != "0" && value != ""
	case float64:
		return value != 0
	case string:
		value = strings.TrimSpace(strings.ToLower(value))
		return value == "1" || value == "true"
	default:
		return false
	}
}
