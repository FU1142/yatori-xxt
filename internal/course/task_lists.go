package course

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type courseTaskListItem struct {
	status     string
	remainTime string
	params     map[string]string
}

func pullWorkListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Work, error) {
	if course.State == 1 {
		return []aggregation.Work{}, nil
	}
	items, err := aggregation.ListWorksContext(ctx, cache, course)
	if err != nil {
		return []aggregation.Work{}, err
	}
	works := make([]aggregation.Work, 0, len(items))
	for _, work := range items {
		if !isCourseTaskOpen(courseTaskListItem{status: work.Status, remainTime: work.RemainTime, params: work.Params}) {
			continue
		}
		if !keepListedWork(work) {
			continue
		}
		if err := aggregation.PopulateWorkScheduleContext(ctx, cache, &work); err != nil && ctx.Err() != nil {
			return []aggregation.Work{}, ctx.Err()
		}
		work.CreatedAt = taskTimeMillis(work.Params["taskcreatetime"])
		work.OpenAt = taskTimeMillis(firstParam(work.Params, "taskopentime", "startAt", "startTime"))
		work.EndAt = taskTimeMillis(firstParam(work.Params, "taskendtime", "endAt", "endTime", "deadline"))
		work.FinishStandard = work.Params["finishstandard"]
		works = append(works, work)
	}
	return works, nil
}

func PullWorkListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Work, error) {
	return pullWorkListContext(ctx, cache, course)
}

func pullExamListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Exam, error) {
	if course.State == 1 {
		return []aggregation.Exam{}, nil
	}
	items, err := aggregation.ListExamsContext(ctx, cache, course)
	if err != nil {
		return []aggregation.Exam{}, err
	}
	exams := make([]aggregation.Exam, 0, len(items))
	for _, exam := range items {
		if !isCourseTaskOpen(courseTaskListItem{status: exam.Status, remainTime: exam.RemainTime, params: exam.Params}) {
			continue
		}
		if !keepListedExam(exam) {
			continue
		}
		if err := aggregation.PopulateExamScheduleContext(ctx, cache, &exam); err != nil && ctx.Err() != nil {
			return []aggregation.Exam{}, ctx.Err()
		}
		exam.CreatedAt = taskTimeMillis(exam.Params["taskcreatetime"])
		exam.OpenAt = taskTimeMillis(firstParam(exam.Params, "taskopentime", "startAt", "startTime"))
		exam.EndAt = taskTimeMillis(firstParam(exam.Params, "taskendtime", "endAt", "endTime", "deadline"))
		exam.FinishStandard = exam.Params["finishstandard"]
		exams = append(exams, exam)
	}
	return exams, nil
}

func keepListedWork(work aggregation.Work) bool {
	return !aggregation.IsCompletedWorkStatus(work.Status) || work.CanRedo
}

func keepListedExam(exam aggregation.Exam) bool {
	return !aggregation.IsCompletedExamStatus(exam.Status) || exam.CanRedo
}

func PullExamListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Exam, error) {
	return pullExamListContext(ctx, cache, course)
}

func isCourseTaskOpen(item courseTaskListItem) bool {
	status := strings.TrimSpace(item.status + " " + item.remainTime)
	if strings.Contains(status, "未开放") || strings.Contains(status, "未开始") || strings.Contains(status, "尚未开始") || strings.Contains(status, "已截止") || strings.Contains(status, "已结束") || strings.Contains(status, "已结课") {
		return false
	}
	now := time.Now()
	start := parseTaskTime(firstParam(item.params, "startAt", "startTime", "beginTime", "begintime", "startat", "starttime"))
	if start != nil && start.After(now) {
		return false
	}
	end := parseTaskTime(firstParam(item.params, "endAt", "endTime", "deadline", "endtime", "endat"))
	return end == nil || !end.Before(now)
}

func TaskScheduleFromParams(params map[string]string, status, remain string) TaskSchedule {
	return TaskSchedule{Status: status, RemainTime: remain, StartAt: parseTaskTime(firstParam(params, "startAt", "startTime", "beginTime", "begintime", "startat", "starttime")), EndAt: parseTaskTime(firstParam(params, "endAt", "endTime", "deadline", "endtime", "endat"))}
}

func firstParam(params map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(params[key]); value != "" {
			return value
		}
	}
	return ""
}

func parseTaskTime(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if number, err := strconv.ParseInt(value, 10, 64); err == nil {
		if number <= 0 {
			return nil
		}
		if number > 1e12 {
			number /= 1000
		}
		parsed := time.Unix(number, 0)
		return &parsed
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04-07:00", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006/01/02 15:04:05", "2006/01/02 15:04"} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return &parsed
		}
		parsed, err = time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			return &parsed
		}
	}
	return nil
}

func taskTimeMillis(value string) int64 {
	parsed := parseTaskTime(value)
	if parsed == nil {
		return 0
	}
	return parsed.UnixMilli()
}
