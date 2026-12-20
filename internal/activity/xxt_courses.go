package activity

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type selectedCourseJob struct {
	index  int
	course aggregation.Course
}

type selectedCourseOutcome struct {
	ready  bool
	course aggregation.Course
	result courseRunResult
}

type deferredCourseError struct {
	err error
}

func (err deferredCourseError) Error() string {
	if err.err == nil {
		return "扫描课程章节失败"
	}
	return err.err.Error()
}

func (err deferredCourseError) Unwrap() error {
	return err.err
}

func (activity *XXTActivity) runSelectedCourses(ctx context.Context, executor *taskExecutor, selected []aggregation.Course) (RunSummary, error) {
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	jobs := make(chan selectedCourseJob, len(selected))
	outcomes := make([]selectedCourseOutcome, len(selected))
	for index, course := range selected {
		jobs <- selectedCourseJob{index: index, course: course}
	}
	close(jobs)

	coordinatorCount := min(executor.workerCount, len(selected))
	var wg sync.WaitGroup
	for range coordinatorCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				if runCtx.Err() != nil {
					return
				}
				result := activity.runSelectedCourse(runCtx, executor, &job.course)
				outcomes[job.index] = selectedCourseOutcome{ready: true, course: job.course, result: result}
			}
		}()
	}
	wg.Wait()
	if err := activity.retryDeferredCourses(runCtx, executor, outcomes); err != nil {
		cancel(err)
	}

	summary, firstErr := activity.summarizeCourseOutcomes(outcomes, context.Cause(runCtx))
	if cause := context.Cause(runCtx); cause != nil {
		return summary, cause
	}
	return summary, firstErr
}

func (activity *XXTActivity) runSelectedCourse(ctx context.Context, sharedExecutor *taskExecutor, course *aggregation.Course) courseRunResult {
	if err := activity.validateCourseCanRun(course); err != nil {
		return courseRunResult{err: err}
	}
	if !activity.scansTaskPoints() {
		return activity.prepareAndRunCourse(ctx, sharedExecutor, course)
	}

	value, err := sharedExecutor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
		return activity.safeScanCourse(jobCtx, worker, course, map[string]struct{}{}, nil)
	})
	if err != nil {
		activity.logCourse(course, "扫描课程失败: "+err.Error())
		if isChapterDataUnavailable(err) {
			return courseRunResult{err: deferredCourseError{err: err}}
		}
		return courseRunResult{err: err}
	}
	initialScan := value.(scanResult)

	if len(initialScan.blocked) > 0 {
		activity.logCourse(course, fmt.Sprintf("检测到 %d 个未开放章节，切换单 worker 串行处理", len(initialScan.blocked)))

		executor := newSerialExecutor(sharedExecutor)
		defer executor.close()
		if err := executor.start(ctx); err != nil {
			return courseRunResult{err: err}
		}
		return activity.runCourseWithInitialScan(ctx, executor, course, &initialScan)
	}

	return activity.runCourseWithInitialScan(ctx, sharedExecutor, course, &initialScan)
}

func (activity *XXTActivity) retryDeferredCourses(ctx context.Context, executor *taskExecutor, outcomes []selectedCourseOutcome) error {
	indexes := make([]int, 0)
	for index := range outcomes {
		var deferred deferredCourseError
		if outcomes[index].ready && errors.As(outcomes[index].result.err, &deferred) {
			indexes = append(indexes, index)
		}
	}
	if len(indexes) == 0 || ctx.Err() != nil {
		return nil
	}

	refreshedCourses, refreshErr := activity.pullCourses(ctx)
	for _, index := range indexes {
		outcome := &outcomes[index]
		course := outcome.course
		if refreshErr == nil {
			if refreshed, ok := matchRefreshedCourse(refreshedCourses, course); ok {
				course = refreshed
			} else {
				activity.logCourse(&course, "刷新后未找到匹配课程，已标记远端状态待确认")
				outcome.result = courseRunResult{unconfirmedCourses: 1}
				continue
			}
		} else {
			activity.logCourse(&course, "刷新课程身份和章节参数失败，已标记远端状态待确认: "+refreshErr.Error())
			outcome.result = courseRunResult{unconfirmedCourses: 1}
			continue
		}
		activity.logCourse(&course, "章节数据暂不可用，已移至队尾并换独立 worker 重试")
		result := activity.retryCourseWithExecutor(ctx, executor, &course)
		var deferred deferredCourseError
		if errors.As(result.err, &deferred) {
			activity.logCourse(&course, "课程章节数据仍不可用，已标记远端状态待确认")
			result = courseRunResult{unconfirmedCourses: 1}
		}
		outcome.course = course
		outcome.result = result
	}
	return nil
}

func matchRefreshedCourse(courses []aggregation.Course, original aggregation.Course) (aggregation.Course, bool) {
	for _, course := range courses {
		if course.Key == original.Key {
			return course, true
		}
	}
	for _, course := range courses {
		if course.CourseID != "" && course.CourseID == original.CourseID {
			return course, true
		}
	}
	return aggregation.Course{}, false
}

func (activity *XXTActivity) retryCourseWithExecutor(ctx context.Context, shared *taskExecutor, course *aggregation.Course) courseRunResult {
	value, err := shared.do(ctx, course, func(jobCtx context.Context, _ *workerSession) (any, error) {
		worker, err := activity.createWorkerSession(jobCtx, nil, -1)
		if err != nil {
			return nil, fmt.Errorf("创建独立重试 worker 失败: %w", err)
		}
		executor := newTaskExecutorWithWorkers(activity, []*workerSession{worker})
		defer executor.close()
		return activity.prepareAndRunCourse(jobCtx, executor, course), nil
	})
	if err != nil {
		return courseRunResult{err: err}
	}
	return value.(courseRunResult)
}

func (activity *XXTActivity) prepareAndRunCourse(ctx context.Context, executor *taskExecutor, course *aggregation.Course) courseRunResult {
	return activity.safeRunCourseWithExecutor(ctx, executor, course)
}

func (activity *XXTActivity) summarizeCourseOutcomes(outcomes []selectedCourseOutcome, cause error) (RunSummary, error) {
	summary := RunSummary{}
	var firstErr error
	for _, outcome := range outcomes {
		if !outcome.ready {
			continue
		}
		result := outcome.result
		if cause == nil {
			failed, unresolved := result.failedUnits, result.unresolvedUnits
			var issue *UnitResult
			if result.err != nil {
				unresolved++
				issue = &UnitResult{Key: "course_error:" + outcome.course.Key, Title: "课程处理", Status: "unresolved", Error: result.err.Error()}
			} else if result.unconfirmedCourses > 0 {
				unresolved++
				issue = &UnitResult{Key: "course_error:" + outcome.course.Key, Title: "课程章节", Status: "unresolved", Error: "课程章节数据不可用，远端状态无法确认"}
			}
			activity.reportProgress(ProgressUpdate{CourseKey: outcome.course.Key, CurrentCourse: outcome.course.CourseName,
				FailedTaskPoints: result.failedTaskPoints, FailedWorks: result.failedWorks, FailedExams: result.failedExams,
				UnresolvedTaskPoints: result.unresolvedTaskPoints, UnresolvedWorks: result.unresolvedWorks, UnresolvedExams: result.unresolvedExams,
				CourseFinished: true, CompletedUnits: result.completedUnits, FailedUnits: failed, UnresolvedUnits: unresolved, UnfinishedUnits: result.unfinishedUnits,
				TotalUnits: result.completedUnits + failed + unresolved + result.unfinishedUnits, UnitResult: issue})
		}
		if result.err != nil && !errors.Is(result.err, context.Canceled) {
			activity.logCourse(&outcome.course, "课程运行失败: "+result.err.Error())
		}
		if result.ok {
			summary.CompletedCourses++
		}
		summary.CompletedUnits += max(result.completedUnits, len(result.completed))
		summary.FailedUnits += result.failedUnits
		summary.FailedTaskPoints += result.failedTaskPoints
		summary.FailedWorks += result.failedWorks
		summary.FailedExams += result.failedExams
		summary.UnresolvedTaskPoints += result.unresolvedTaskPoints
		summary.UnresolvedWorks += result.unresolvedWorks
		summary.UnresolvedExams += result.unresolvedExams
		summary.UnresolvedUnits += result.unresolvedUnits
		summary.UnfinishedUnits += result.unfinishedUnits
		summary.UnconfirmedCourses += result.unconfirmedCourses
		summary.DeferredUnits += result.deferredUnits
		if result.err != nil && !errors.Is(result.err, context.Canceled) {
			summary.FailedCourses++
			if firstErr == nil {
				firstErr = result.err
			}
		}
	}
	if cause != nil {
		return summary, cause
	}
	return summary, firstErr
}
