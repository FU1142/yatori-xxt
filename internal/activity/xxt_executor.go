package activity

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type executorWork func(context.Context, *workerSession) (any, error)

type executorJob struct {
	activity *XXTActivity
	done     func()
	limit    chan struct{}
	ctx      context.Context
	course   *aggregation.Course
	tag      int
	work     executorWork
	results  chan<- executorResult
}

type executorResult struct {
	tag   int
	value any
	err   error
}

func (activity *XXTActivity) acquireWorkExamSlot(ctx context.Context) (func(), error) {
	activity.workExamSlotOnce.Do(func() {
		activity.workExamSlot = make(chan struct{}, 1)
	})
	select {
	case activity.workExamSlot <- struct{}{}:
		return func() { <-activity.workExamSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type taskExecutor struct {
	activity    *XXTActivity
	workerCount int
	jobs        chan executorJob
	mediaSlots  chan struct{}
	wg          sync.WaitGroup
	startOnce   sync.Once
	startErr    error
	closeOnce   sync.Once
	shared      *taskExecutor
	parent      *taskExecutor
	release     func()
	jobWG       sync.WaitGroup
	jobSlots    chan struct{}
}

func newTaskExecutor(activity *XXTActivity, workerCount int) *taskExecutor {
	executor := &taskExecutor{activity: activity, workerCount: max(workerCount, 1)}
	if workerCount == 1 {
		executor.jobSlots = make(chan struct{}, 1)
	}
	return executor
}

func newSerialExecutor(parent *taskExecutor) *taskExecutor {
	executor := newTaskExecutor(parent.activity, 1)
	executor.parent = parent
	return executor
}

func newTaskExecutorWithWorkers(activity *XXTActivity, workers []*workerSession) *taskExecutor {
	if len(workers) == 0 {
		workers = []*workerSession{{}}
	}
	executor := &taskExecutor{
		activity:    activity,
		workerCount: len(workers),
		jobs:        make(chan executorJob, max(len(workers), 1)),
		mediaSlots:  make(chan struct{}, len(workers)),
	}
	for _, worker := range workers {
		executor.wg.Add(1)
		go executor.runWorker(worker)
	}
	executor.startOnce.Do(func() {})
	return executor
}

func (executor *taskExecutor) start(ctx context.Context) error {
	executor.startOnce.Do(func() {
		if executor.parent != nil {
			executor.startErr = executor.parent.start(ctx)
			if executor.startErr == nil {
				executor.jobs, executor.mediaSlots = executor.parent.jobs, executor.parent.mediaSlots
				executor.release = func() {}
			}
			return
		}
		if executor.activity.AccountWorkers != nil && executor.workerCount <= executor.activity.taskWorkerCount() {
			pool, release, err := executor.activity.AccountWorkers.acquire(ctx, executor.activity)
			executor.startErr = err
			if err == nil {
				executor.shared, executor.release = pool, release
				executor.jobs, executor.mediaSlots = pool.jobs, pool.mediaSlots
			}
			return
		}
		workers := make([]*workerSession, 0, executor.workerCount)
		for workerIndex := 0; workerIndex < executor.workerCount; workerIndex++ {
			worker, err := executor.activity.createWorkerSession(ctx, nil, workerIndex)
			if err != nil {
				executor.startErr = fmt.Errorf("创建任务 worker %d/%d 失败: %w", workerIndex+1, executor.workerCount, err)
				return
			}
			workers = append(workers, worker)
		}
		executor.jobs = make(chan executorJob, executor.workerCount)
		executor.mediaSlots = make(chan struct{}, executor.workerCount)
		for _, worker := range workers {
			executor.wg.Add(1)
			go executor.runWorker(worker)
		}
	})
	return executor.startErr
}

func (executor *taskExecutor) runWorker(worker *workerSession) {
	defer executor.wg.Done()
	for job := range executor.jobs {
		job.results <- executor.runJob(worker, job)
		if job.done != nil {
			job.done()
		}
	}
}

func (executor *taskExecutor) runJob(worker *workerSession, job executorJob) (result executorResult) {
	result.tag = job.tag
	owner := executor.activity
	if job.activity != nil {
		owner = job.activity
	}
	if job.limit != nil {
		select {
		case job.limit <- struct{}{}:
			defer func() { <-job.limit }()
		case <-job.ctx.Done():
			result.err = job.ctx.Err()
			return result
		}
	}
	if err := job.ctx.Err(); err != nil {
		result.err = err
		return result
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			owner.logError(fmt.Sprintf("任务 worker 异常 tag=%d course=%+v", job.tag, job.course), fmt.Errorf("%v\n%s", recovered, debug.Stack()))
			result.value = nil
			result.err = fmt.Errorf("任务 worker 异常: %v", recovered)
		}
	}()
	if err := owner.bindWorkerToCourse(worker, job.course); err != nil {
		result.err = err
		return result
	}
	result.value, result.err = job.work(job.ctx, worker)
	return result
}

func (executor *taskExecutor) do(ctx context.Context, course *aggregation.Course, work executorWork) (any, error) {
	if err := executor.start(ctx); err != nil {
		return nil, err
	}
	results := make(chan executorResult, 1)
	job := executor.trackJob(executorJob{ctx: ctx, course: course, work: work, results: results})
	select {
	case executor.jobs <- job:
	case <-ctx.Done():
		job.done()
		return nil, ctx.Err()
	}
	select {
	case result := <-results:
		return result.value, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (executor *taskExecutor) close() {
	executor.closeOnce.Do(func() {
		executor.jobWG.Wait()
		if executor.release != nil {
			executor.release()
			return
		}
		if executor.jobs == nil {
			return
		}
		close(executor.jobs)
		executor.wg.Wait()
	})
}

func (activity *XXTActivity) bindWorkerToCourse(worker *workerSession, course *aggregation.Course) error {
	if worker == nil {
		return errors.New("任务 worker 会话不存在")
	}
	if course == nil || worker.remoteSession == nil {
		return nil
	}
	userID := activity.courseUserIDValue()
	if userID == "" {
		return fmt.Errorf("课程用户 ID 不存在: %s", course.CourseName)
	}
	worker.remoteSession.UserID = userID
	return nil
}

func (executor *taskExecutor) trackJob(job executorJob) executorJob {
	executor.jobWG.Add(1)
	job.activity = executor.activity
	job.limit = executor.jobSlots
	job.done = executor.jobWG.Done
	return job
}
