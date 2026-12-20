package activity

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func waitWorkerStarts(t *testing.T, started <-chan string, count int) {
	t.Helper()
	for range count {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("worker jobs did not start")
		}
	}
}

func TestAccountWorkersShareDefaultSlotsAndKeepTaskContext(t *testing.T) {
	const wantWorkers = config.DefaultWorkerCount
	pools := NewAccountWorkerPools()
	var creates, active, peak atomic.Int32
	started := make(chan string, 30)
	finish := make(chan struct{})
	var finishOnce sync.Once
	release := func() { finishOnce.Do(func() { close(finish) }) }
	defer release()
	executors := []*taskExecutor{}
	for _, taskID := range []string{"task-a", "task-b"} {
		act := &XXTActivity{User: config.User{AccountID: "same-account"}, AccountWorkers: pools,
			createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
				creates.Add(1)
				return &workerSession{remoteSession: &xuexitongApi.Session{}}, nil
			}}
		act.setCourseUserID(taskID)
		act.SetProgressReporter(func(update ProgressUpdate) {
			if update.Message != taskID {
				t.Errorf("callback task = %s, want %s", update.Message, taskID)
			}
		})
		executor := act.taskExecutor()
		if err := executor.start(context.Background()); err != nil {
			t.Fatal(err)
		}
		executors = append(executors, executor)
	}
	if creates.Load() != wantWorkers {
		t.Fatalf("created workers = %d, want %d", creates.Load(), wantWorkers)
	}
	errors := make(chan error, 24)
	var wg sync.WaitGroup
	for _, executor := range executors {
		for range 12 {
			wg.Add(1)
			go func(executor *taskExecutor) {
				defer wg.Done()
				owner := executor.activity
				ctx := context.WithValue(context.Background(), struct{}{}, owner.courseUserIDValue())
				_, err := executor.do(ctx, &aggregation.Course{Key: owner.courseUserIDValue()}, func(jobCtx context.Context, worker *workerSession) (any, error) {
					if worker.remoteSession.UserID != owner.courseUserIDValue() || jobCtx.Value(struct{}{}) != owner.courseUserIDValue() {
						return nil, fmt.Errorf("task context crossed: user=%s task=%s", worker.remoteSession.UserID, owner.courseUserIDValue())
					}
					n := active.Add(1)
					for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
					}
					defer active.Add(-1)
					started <- owner.courseUserIDValue()
					<-finish
					owner.reportProgress(ProgressUpdate{Message: owner.courseUserIDValue()})
					return nil, nil
				})
				errors <- err
			}(executor)
		}
	}
	waitWorkerStarts(t, started, wantWorkers)
	if active.Load() != wantWorkers {
		t.Fatalf("active workers = %d", active.Load())
	}
	release()
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, executor := range executors {
		executor.close()
	}
	if peak.Load() != wantWorkers || len(pools.pools) != 0 {
		t.Fatalf("peak=%d pools=%d", peak.Load(), len(pools.pools))
	}
}

func TestAccountWorkersKeepOtherTaskAliveAfterCancellation(t *testing.T) {
	pools := NewAccountWorkerPools()
	newExecutor := func() *taskExecutor {
		act := &XXTActivity{User: config.User{AccountID: "account"}, AccountWorkers: pools,
			createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
				return &workerSession{}, nil
			}}
		executor := newTaskExecutor(act, 3)
		if err := executor.start(context.Background()); err != nil {
			t.Fatal(err)
		}
		return executor
	}
	first, second := newExecutor(), newExecutor()
	defer second.close()
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = first.do(ctx, nil, func(ctx context.Context, _ *workerSession) (any, error) {
			started <- "first"
			<-ctx.Done()
			return nil, ctx.Err()
		})
		first.close()
	}()
	waitWorkerStarts(t, started, 1)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("canceled task did not release jobs")
	}
	value, err := second.do(context.Background(), nil, func(context.Context, *workerSession) (any, error) { return "second", nil })
	if err != nil || value != "second" {
		t.Fatalf("remaining task: value=%v error=%v", value, err)
	}
}

func TestAccountCancellationDoesNotCrossClientBoundary(t *testing.T) {
	pools := NewAccountWorkerPools()
	newExecutor := func(accountID string) *taskExecutor {
		act := &XXTActivity{User: config.User{AccountID: accountID}, AccountWorkers: pools,
			createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
				return &workerSession{}, nil
			}}
		executor := newTaskExecutor(act, 3)
		if err := executor.start(context.Background()); err != nil {
			t.Fatal(err)
		}
		return executor
	}
	executorA := newExecutor("account-a")
	executorB := newExecutor("account-b")
	defer executorA.close()
	defer executorB.close()

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	started := make(chan string, 2)
	finishB := make(chan struct{})
	doneA := make(chan error, 1)
	doneB := make(chan error, 1)
	go func() {
		_, err := executorA.do(ctxA, nil, func(ctx context.Context, _ *workerSession) (any, error) {
			started <- "account-a"
			<-ctx.Done()
			return nil, ctx.Err()
		})
		doneA <- err
	}()
	go func() {
		_, err := executorB.do(context.Background(), nil, func(ctx context.Context, _ *workerSession) (any, error) {
			started <- "account-b"
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-finishB:
				return "account-b", nil
			}
		})
		doneB <- err
	}()
	waitWorkerStarts(t, started, 2)
	cancelA()
	select {
	case err := <-doneA:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("account A error = %v, want canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("account A cancellation did not release its worker")
	}
	select {
	case err := <-doneB:
		t.Fatalf("account B ended when account A was canceled: %v", err)
	default:
	}
	close(finishB)
	select {
	case err := <-doneB:
		if err != nil {
			t.Fatalf("account B error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("account B did not continue after account A cancellation")
	}
}

func TestSerialCourseUsesExistingPool(t *testing.T) {
	act := &XXTActivity{createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
		return &workerSession{}, nil
	}}
	parent := newTaskExecutor(act, 3)
	defer parent.close()
	serial := newSerialExecutor(parent)
	defer serial.close()
	if err := serial.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if serial.jobs != parent.jobs {
		t.Fatal("serial course created a separate worker pool")
	}
	var active, peak atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := serial.do(context.Background(), nil, func(context.Context, *workerSession) (any, error) {
				n := active.Add(1)
				for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
				}
				defer active.Add(-1)
				time.Sleep(time.Millisecond)
				return nil, nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() != 1 {
		t.Fatalf("serial concurrency = %d", peak.Load())
	}
}
