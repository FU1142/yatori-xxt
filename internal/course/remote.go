package course

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"log"
	"strconv"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func DefaultPullCourses(user config.User) ([]aggregation.Course, error) {
	return DefaultPullCoursesContext(context.Background(), user)
}

func DefaultPullCoursesContext(ctx context.Context, user config.User) ([]aggregation.Course, error) {
	result, err := DefaultListCoursesResultContext(ctx, user)
	return result.Courses, err
}

func DefaultListCoursesResultContext(ctx context.Context, user config.User) (CatalogResult, error) {
	return pullCourseCatalogResultWith(ctx, func(ctx context.Context) (*xuexitongApi.Session, error) {
		cache := xxt.NewSession(user.Account, user.Password)
		if err := xxt.Login(ctx, cache); err != nil {
			return nil, err
		}
		return cache, nil
	})
}

func PullCoursesWithSession(sessions xxt.Acquirer, user config.User) ([]aggregation.Course, error) {
	return PullCoursesWithSessionContext(context.Background(), sessions, user)
}

func PullCoursesWithSessionContext(ctx context.Context, sessions xxt.Acquirer, user config.User) ([]aggregation.Course, error) {
	result, err := ListCoursesResultWithSessionContext(ctx, sessions, user)
	return result.Courses, err
}

func ListCoursesResultWithSessionContext(ctx context.Context, sessions xxt.Acquirer, user config.User) (CatalogResult, error) {
	return pullCourseCatalogResultWith(ctx, func(ctx context.Context) (*xuexitongApi.Session, error) {
		return acquireTaskSession(ctx, sessions, user)
	})
}

func pullCourseCatalogResultWith(ctx context.Context, acquire func(context.Context) (*xuexitongApi.Session, error)) (CatalogResult, error) {
	var result CatalogResult
	err := runWithTimeout(ctx, defaultRemoteCallTimeout, func(callCtx context.Context) error {
		cache, err := acquire(callCtx)
		if err != nil {
			return err
		}
		pulled, err := ListCoursesResultContext(callCtx, cache)
		if err != nil {
			return err
		}
		result = pulled
		return nil
	})
	return result, err
}

func DefaultPullDetail(user config.User, classID string) (*Detail, error) {
	return pullDetailWith(context.Background(), classID, func(ctx context.Context) (*xuexitongApi.Session, error) {
		cache := xxt.NewSession(user.Account, user.Password)
		if err := xxt.Login(ctx, cache); err != nil {
			return nil, err
		}
		return cache, nil
	})
}

func PullDetailWithSession(sessions xxt.Acquirer, user config.User, classID string) (*Detail, error) {
	return pullDetailWith(context.Background(), classID, func(ctx context.Context) (*xuexitongApi.Session, error) {
		return acquireTaskSession(ctx, sessions, user)
	})
}

func PullDetailForCourseWithSessionContext(ctx context.Context, sessions xxt.Acquirer, user config.User, selected aggregation.Course) (*Detail, error) {
	return pullDetailForCourseWith(ctx, selected, func(ctx context.Context) (*xuexitongApi.Session, error) {
		return acquireTaskSession(ctx, sessions, user)
	})
}

func PullWorksForCourseWithSessionContext(ctx context.Context, sessions xxt.Acquirer, user config.User, selected aggregation.Course) ([]aggregation.Work, error) {
	cache, err := acquireTaskSession(ctx, sessions, user)
	if err != nil {
		return nil, err
	}
	return pullWorkListContext(ctx, cache, selected)
}

func PullExamsForCourseWithSessionContext(ctx context.Context, sessions xxt.Acquirer, user config.User, selected aggregation.Course) ([]aggregation.Exam, error) {
	cache, err := acquireTaskSession(ctx, sessions, user)
	if err != nil {
		return nil, err
	}
	return pullExamListContext(ctx, cache, selected)
}

func acquireTaskSession(ctx context.Context, sessions xxt.Acquirer, user config.User) (*xuexitongApi.Session, error) {
	return xxt.NewClient(sessions, user.AccountID).Acquire(ctx)
}

func pullDetailWith(ctx context.Context, classID string, acquire func(context.Context) (*xuexitongApi.Session, error)) (*Detail, error) {
	cache, err := acquire(ctx)
	if err != nil {
		return nil, err
	}
	courses, err := ListCoursesContext(ctx, cache)
	if err != nil {
		return nil, err
	}
	for _, item := range courses {
		if item.Key == classID {
			return pullDetailForCourseWith(ctx, item, acquire)
		}
	}
	return nil, errors.New("课程不存在")
}

func pullDetailForCourseWith(ctx context.Context, selected aggregation.Course, acquire func(context.Context) (*xuexitongApi.Session, error)) (*Detail, error) {
	if selected.State == 1 {
		return &Detail{
			Course:         selected,
			Works:          []aggregation.Work{},
			Exams:          []aggregation.Exam{},
			Documents:      []Document{},
			TaskPoints:     []TaskPoint{},
			PartialReasons: []string{},
		}, nil
	}
	var detail *Detail
	err := runWithTimeout(ctx, defaultRemoteCallTimeout, func(callCtx context.Context) error {
		cache, err := acquire(callCtx)
		if err != nil {
			return err
		}

		clazzID, err := strconv.Atoi(selected.Key)
		if err != nil {
			return err
		}
		courseID, err := strconv.Atoi(selected.CourseID)
		if err != nil {
			return err
		}
		chapters, _, err := aggregation.FetchCourseOutlineContext(callCtx, cache, selected.Cpi, clazzID)
		if err != nil {
			return err
		}
		type workResult struct {
			items     []aggregation.Work
			schedules []TaskSchedule
			err       error
		}
		type examResult struct {
			items     []aggregation.Exam
			schedules []TaskSchedule
			err       error
		}
		worksResult := make(chan workResult, 1)
		examsResult := make(chan examResult, 1)
		go func() {
			workerCache, acquireErr := acquire(callCtx)
			if acquireErr != nil {
				worksResult <- workResult{items: []aggregation.Work{}, schedules: []TaskSchedule{}, err: acquireErr}
				return
			}
			works, workErr := pullWorkListContext(callCtx, workerCache, selected)
			if workErr != nil {
				works = []aggregation.Work{}
			}
			schedules := make([]TaskSchedule, 0, len(works))
			for _, work := range works {
				schedules = append(schedules, TaskScheduleFromParams(work.Params, work.Status, work.RemainTime))
			}
			worksResult <- workResult{items: works, schedules: schedules, err: workErr}
		}()
		go func() {
			workerCache, acquireErr := acquire(callCtx)
			if acquireErr != nil {
				examsResult <- examResult{items: []aggregation.Exam{}, schedules: []TaskSchedule{}, err: acquireErr}
				return
			}
			exams, examErr := pullExamListContext(callCtx, workerCache, selected)
			if examErr != nil {
				exams = []aggregation.Exam{}
			}
			schedules := make([]TaskSchedule, 0, len(exams))
			for _, exam := range exams {
				schedules = append(schedules, TaskScheduleFromParams(exam.Params, exam.Status, exam.RemainTime))
			}
			examsResult <- examResult{items: exams, schedules: schedules, err: examErr}
		}()

		nodes := make([]int, 0, len(chapters.Knowledge))
		for _, item := range chapters.Knowledge {
			nodes = append(nodes, item.ID)
		}
		blocked := summarizeBlockedChapters(chapters)
		incomplete := false
		partialReasons := make([]string, 0, 4)
		if len(nodes) > 0 {
			if updated, stats, pointErr := fetchChapterStats(callCtx, cache, nodes, chapters, clazzID, atoiOrZero(cache.UserID), selected.Cpi, courseID); pointErr == nil {
				chapters = updated
				blocked = stats
			} else {
				incomplete = true
				partialReasons = append(partialReasons, "chapter_status_error")
				log.Printf("课程章节状态拉取失败 classId=%s: %v", selected.Key, pointErr)
			}
		}

		documents, taskPoints, readTaskPointCount, documentErr, documentIncomplete := collectXXTDocumentsConcurrent(callCtx, acquire, &selected, chapters, nodes, courseID)
		incomplete = incomplete || documentIncomplete || documentErr != nil
		if documentErr != nil {
			partialReasons = append(partialReasons, "documents_error")
			documents = []Document{}
		}
		works := <-worksResult
		exams := <-examsResult
		incomplete = incomplete || works.err != nil || exams.err != nil
		if works.err != nil {
			partialReasons = append(partialReasons, "works_error")
		}
		if exams.err != nil {
			partialReasons = append(partialReasons, "exams_error")
		}

		detail = &Detail{
			Course:               selected,
			Chapters:             chapters,
			Works:                works.items,
			Exams:                exams.items,
			WorkSchedules:        works.schedules,
			ExamSchedules:        exams.schedules,
			Documents:            documents,
			TaskPoints:           taskPoints,
			TaskPointCount:       len(taskPoints),
			TaskPointsIncomplete: documentIncomplete,
			Incomplete:           incomplete,
			PartialReasons:       partialReasons,
			BlockedChapterCount:  blocked.ChapterCount,
			BlockedPointCount:    blocked.PointCount,
			HasReadTaskPoints:    readTaskPointCount > 0,
			ReadTaskPointCount:   readTaskPointCount,
		}
		return nil
	})
	return detail, err
}

func summarizeBlockedChapters(chapters aggregation.ChapterList) BlockedStats {
	stats := BlockedStats{}
	for _, item := range chapters.Knowledge {
		if item.Status != "close" {
			continue
		}
		stats.ChapterCount++
		remaining := item.PointTotal - item.PointFinished
		if remaining > 0 {
			stats.PointCount += remaining
		}
	}
	return stats
}

func atoiOrZero(value string) int {
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return number
}
