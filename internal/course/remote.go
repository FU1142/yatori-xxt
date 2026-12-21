package course

import (
	"context"
	"errors"

	"strconv"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

const defaultRemoteCallTimeout = 90 * time.Second

func runWithTimeout(parent context.Context, timeout time.Duration, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	err := fn(ctx)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return xxt.ErrRemoteTimeout
	}
	return err
}

func pullCourseCatalogResultWith(ctx context.Context, acquire func(context.Context) (*xuexitongApi.Session, error)) (CatalogResult, error) {
	var result CatalogResult
	err := runWithTimeout(ctx, defaultRemoteCallTimeout, func(callCtx context.Context) error {
		cache, err := acquire(callCtx)
		if err != nil {
			return err
		}
		result.Courses, err = ListCoursesContext(callCtx, cache)
		return err
	})
	return result, err
}

func pullDetailForCourseWith(ctx context.Context, selected aggregation.Course, acquire func(context.Context) (*xuexitongApi.Session, error)) (*Detail, error) {
	if selected.State == 1 {
		return &Detail{Course: selected}, nil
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
		var works []aggregation.Work
		var exams []aggregation.Exam
		var workErr, examErr error
		var group sync.WaitGroup
		group.Go(func() {
			worker, err := acquire(callCtx)
			if err != nil {
				workErr = err
				return
			}
			works, workErr = pullWorkListContext(callCtx, worker, selected)
		})
		group.Go(func() {
			worker, err := acquire(callCtx)
			if err != nil {
				examErr = err
				return
			}
			exams, examErr = pullExamListContext(callCtx, worker, selected)
		})

		nodes := make([]int, 0, len(chapters.Knowledge))
		for _, item := range chapters.Knowledge {
			nodes = append(nodes, item.ID)
		}
		incomplete := false
		partialReasons := make([]string, 0, 4)
		if len(nodes) > 0 {
			if _, pointErr := FetchChapterPointStatus(callCtx, cache, nodes, &chapters, clazzID, AtoiOrZero(cache.UserID), selected.Cpi, courseID); pointErr != nil {
				incomplete = true
				partialReasons = append(partialReasons, "chapter_status_error")

			}
		}

		documents, taskPoints, _, documentErr, documentIncomplete := collectXXTDocumentsConcurrent(callCtx, acquire, &selected, chapters, nodes, courseID)
		incomplete = incomplete || documentIncomplete || documentErr != nil
		if documentErr != nil {
			partialReasons = append(partialReasons, "documents_error")
			documents = []Document{}
		}
		group.Wait()
		incomplete = incomplete || workErr != nil || examErr != nil
		if workErr != nil {
			partialReasons = append(partialReasons, "works_error")
		}
		if examErr != nil {
			partialReasons = append(partialReasons, "exams_error")
		}

		detail = &Detail{
			Course:     selected,
			Chapters:   chapters,
			Works:      works,
			Exams:      exams,
			Documents:  documents,
			TaskPoints: taskPoints,

			TaskPointsIncomplete: documentIncomplete,
			Incomplete:           incomplete,
			PartialReasons:       partialReasons,
		}
		return nil
	})
	return detail, err
}

func AtoiOrZero(value string) int {
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return number
}
