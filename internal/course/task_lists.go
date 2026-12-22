package course

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type courseTaskListItem struct {
	status     string
	remainTime string
	params     map[string]string
}

var scheduleSlots = make(chan struct{}, 16)

func loadSchedules(ctx context.Context, count int, load func(int)) error {
	var group sync.WaitGroup
	for i := range count {
		select {
		case scheduleSlots <- struct{}{}:
			group.Go(func() {
				defer func() { <-scheduleSlots }()
				if ctx.Err() == nil {
					load(i)
				}
			})
		case <-ctx.Done():
			group.Wait()
			return ctx.Err()
		}
	}
	group.Wait()
	return ctx.Err()
}

func pullWorkListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Work, error) {
	if course.State == 1 {
		return []aggregation.Work{}, nil
	}
	items, err := aggregation.ListWorksContext(ctx, cache, course)
	if err != nil {
		return []aggregation.Work{}, err
	}
	err = loadSchedules(ctx, len(items), func(i int) {
		work := &items[i]
		if err := aggregation.PopulateWorkScheduleContext(ctx, cache, work); err != nil {
			work.DeadlineFailed = true
		}
		work.CreatedAt = taskTimeMillis(work.Params["taskcreatetime"])
		work.OpenAt = taskTimeMillis(firstParam(work.Params, "taskopentime", "startAt", "startTime"))
		work.EndAt = taskTimeMillis(firstParam(work.Params, "taskendtime", "endAt", "endTime", "deadline"))
		work.FinishStandard = work.Params["finishstandard"]
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func pullExamListContext(ctx context.Context, cache *xuexitongApi.Session, course aggregation.Course) ([]aggregation.Exam, error) {
	if course.State == 1 {
		return []aggregation.Exam{}, nil
	}
	items, err := aggregation.ListExamsContext(ctx, cache, course)
	if err != nil {
		return []aggregation.Exam{}, err
	}
	err = loadSchedules(ctx, len(items), func(i int) {
		exam := &items[i]
		if err := aggregation.PopulateExamScheduleContext(ctx, cache, exam); err != nil {
			exam.DeadlineFailed = true
		}
		exam.CreatedAt = taskTimeMillis(exam.Params["taskcreatetime"])
		exam.OpenAt = taskTimeMillis(firstParam(exam.Params, "taskopentime", "startAt", "startTime"))
		exam.EndAt = taskTimeMillis(firstParam(exam.Params, "taskendtime", "endAt", "endTime", "deadline"))
		exam.FinishStandard = exam.Params["finishstandard"]
	})
	if err != nil {
		return nil, err
	}
	return items, nil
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
