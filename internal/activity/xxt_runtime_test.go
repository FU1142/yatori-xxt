package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestRunReturnsErrorWhenNoCoursesMatch(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return nil, nil
		},
	}

	result := act.Run(context.Background())
	if result.Err == nil || !strings.Contains(result.Err.Error(), "没有匹配的待学习课程") {
		t.Fatalf("Run() error = %v, want no-course error", result.Err)
	}
}

func TestRunFailsForNotStartedCourse(t *testing.T) {
	user := configUserForTest()
	var sessionCreates int32
	act := &XXTActivity{
		User: user,
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{
				Key:        "course-1",
				CourseID:   "course-1",
				CourseName: "课程A",
				IsStart:    false,
			}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			return &workerSession{name: "worker"}, nil
		},
	}

	if result := act.Run(context.Background()); result.Err == nil || !strings.Contains(result.Err.Error(), "尚未开课") {
		t.Fatalf("Run() error = %v, want not-started course error", result.Err)
	}
	if got := atomic.LoadInt32(&sessionCreates); got != 0 {
		t.Fatalf("sessionCreates = %d, want 0 for skipped study-only course", got)
	}
}

func TestTypedTaskRunsOnlySelectedPipeline(t *testing.T) {
	for _, test := range []struct {
		kind      string
		wantScans int32
		wantWorks int32
		wantExams int32
	}{
		{kind: config.TaskKindTaskPoints, wantScans: 1},
		{kind: config.TaskKindWorks, wantWorks: 1},
		{kind: config.TaskKindExams, wantExams: 1},
	} {
		t.Run(test.kind, func(t *testing.T) {
			user := configUserForTest()
			user.TaskKind = test.kind
			var scans, works, exams int32
			act := &XXTActivity{
				User: user,
				pullCourses: func(context.Context) ([]aggregation.Course, error) {
					return []aggregation.Course{{Key: "class-1", CourseName: "课程 A", IsStart: true}}, nil
				},
				createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
					return &workerSession{}, nil
				},
				scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
					atomic.AddInt32(&scans, 1)
					return scanResult{}, nil
				},
				runCourseWork: func(context.Context, *workerSession, *aggregation.Course, runProgressState) runProgressState {
					atomic.AddInt32(&works, 1)
					return runProgressState{}
				},
				runCourseExamUnits: func(context.Context, *workerSession, *aggregation.Course, runProgressState) runProgressState {
					atomic.AddInt32(&exams, 1)
					return runProgressState{}
				},
			}
			if result := act.Run(context.Background()); result.Err != nil {
				t.Fatalf("Run() error = %v", result.Err)
			}
			if scans != test.wantScans || works != test.wantWorks || exams != test.wantExams {
				t.Fatalf("calls scan=%d work=%d exam=%d", scans, works, exams)
			}
		})
	}
}

func TestSelectedSavedWorkAndExamSucceedWithoutCompletionVerification(t *testing.T) {
	for _, kind := range []string{config.TaskKindWorks, config.TaskKindExams} {
		t.Run(kind, func(t *testing.T) {
			user := configUserForTest()
			user.TaskKind = kind
			user.TaskTargets = []config.TaskTarget{{ClassID: "class-1", ItemIDs: []string{"selected"}}}
			user.CoursesCustom.WorkAutoSubmit = 0
			user.CoursesCustom.ExamAutoSubmit = 0
			var saves, scans int
			var savedState runProgressState
			save := func(_ context.Context, _ *workerSession, _ *aggregation.Course, state runProgressState) runProgressState {
				saves++
				state.total++
				state.completed++
				savedState = state
				return state
			}
			act := &XXTActivity{
				User: user,
				createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
					return &workerSession{}, nil
				},
				scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
					scans++
					return scanResult{}, errors.New("save-only task must not scan chapters")
				},
				runCourseWork:      save,
				runCourseExamUnits: save,
			}
			result := act.runCourse(context.Background(), &aggregation.Course{Key: "class-1", CourseName: "课程 A", IsStart: true})
			if result.err != nil || !result.ok || result.completedUnits != 1 || result.unresolvedUnits != 0 || result.failedUnits != 0 {
				t.Fatalf("runCourse() = %+v, want one successfully saved unit", result)
			}
			if saves != 1 || scans != 0 {
				t.Fatalf("calls save=%d scan=%d, want 1, 0", saves, scans)
			}
			if savedState.total != 1 || savedState.completed != 1 || savedState.unresolved != 0 {
				t.Fatalf("state = %+v, want total=1 completed=1 unresolved=0", savedState)
			}
		})
	}
}

func TestRunReportsUnresolvedScanWithoutRunnableUnits(t *testing.T) {
	var updates []ProgressUpdate
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "class-1", CourseName: "课程 A", IsStart: true}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			return scanResult{unresolved: map[string]struct{}{"scan-error": {}}}, nil
		},
	}
	act.SetProgressReporter(func(update ProgressUpdate) { updates = append(updates, update) })

	result := act.Run(context.Background())
	if result.Err != nil || result.UnresolvedUnits != 1 {
		t.Fatalf("Run() = %+v, want one unresolved unit", result)
	}
	for _, update := range updates {
		if update.UnresolvedUnits == 1 && update.TotalUnits == 1 {
			return
		}
	}
	t.Fatalf("progress updates = %+v, want persisted unresolved unit", updates)
}

func TestRunRescansTransientUnresolvedScanIssue(t *testing.T) {
	var scans int
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "class-1", CourseName: "课程 A", IsStart: true}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			scans++
			if scans == 1 {
				return scanResult{unresolved: map[string]struct{}{"scan-error": {}}}, nil
			}
			return scanResult{unresolved: map[string]struct{}{}}, nil
		},
	}

	result := act.Run(context.Background())
	if result.Err != nil || result.UnresolvedUnits != 0 || scans != 2 {
		t.Fatalf("Run() = %+v after %d scans, want recovered result after rescan", result, scans)
	}
}

func TestExamTaskSkipsFinishedCourse(t *testing.T) {
	user := configUserForTest()
	user.TaskKind = config.TaskKindExams
	var examRuns int32
	act := &XXTActivity{
		User: user,
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "class-1", CourseName: "已结课", State: 1}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{}, nil
		},
		runCourseExamUnits: func(context.Context, *workerSession, *aggregation.Course, runProgressState) runProgressState {
			atomic.AddInt32(&examRuns, 1)
			return runProgressState{}
		},
	}
	if result := act.Run(context.Background()); result.Err != nil {
		t.Fatalf("Run() error = %v", result.Err)
	}
	if got := atomic.LoadInt32(&examRuns); got != 0 {
		t.Fatalf("examRuns = %d, want 0 for finished course", got)
	}
}

func TestRunProcessesCoursesConcurrentlyWithMediaUnitsByDefault(t *testing.T) {
	var activeCourses int32
	var peakCourses int32
	var scanCalls int32
	var sessionCreates int32
	var activeUnits int32
	var peakConcurrentUnits int32
	var peakUnits int32
	var courseUnitCounts sync.Map
	courseMeeting := newRendezvous(2)

	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(ctx context.Context) ([]aggregation.Course, error) {
			courses := make([]aggregation.Course, 7)
			for i := range courses {
				courses[i] = aggregation.Course{
					Key:        fmt.Sprintf("%d", i+1),
					CourseID:   "course-id",
					CourseName: fmt.Sprintf("课程%d", i+1),
					IsStart:    true,
				}
			}
			return courses, nil
		},
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			atomic.AddInt32(&scanCalls, 1)
			current := atomic.AddInt32(&activeCourses, 1)
			for {
				old := atomic.LoadInt32(&peakCourses)
				if current <= old || atomic.CompareAndSwapInt32(&peakCourses, old, current) {
					break
				}
			}
			courseMeeting.wait()
			atomic.AddInt32(&activeCourses, -1)
			unitMeeting := newRendezvous(2)
			units := make([]taskUnit, 2)
			for i := range units {
				units[i] = taskUnit{
					Key:    fmt.Sprintf("%s-task-%d", course.Key, i),
					Meta:   taskMeta{CourseKey: course.Key, CourseName: course.CourseName, Title: fmt.Sprintf("任务点%d", i)},
					Serial: true,
					Run: func(context.Context, *workerSession) error {
						courseCounterValue, _ := courseUnitCounts.LoadOrStore(course.Key, new(int32))
						courseActive := atomic.AddInt32(courseCounterValue.(*int32), 1)
						concurrent := atomic.AddInt32(&activeUnits, 1)
						for {
							old := atomic.LoadInt32(&peakConcurrentUnits)
							if concurrent <= old || atomic.CompareAndSwapInt32(&peakConcurrentUnits, old, concurrent) {
								break
							}
						}
						for {
							old := atomic.LoadInt32(&peakUnits)
							if courseActive <= old || atomic.CompareAndSwapInt32(&peakUnits, old, courseActive) {
								break
							}
						}
						unitMeeting.wait()
						atomic.AddInt32(courseCounterValue.(*int32), -1)
						atomic.AddInt32(&activeUnits, -1)
						return nil
					},
				}
			}
			return scanResult{units: units}, nil
		},
		runCourseExams: func(ctx context.Context, session *workerSession, course *aggregation.Course) error {
			return nil
		},
	}

	if result := act.Run(context.Background()); result.Err != nil {
		t.Fatalf("Run() error = %v", result.Err)
	}
	if got := atomic.LoadInt32(&peakCourses); got <= 1 || got > config.DefaultWorkerCount {
		t.Fatalf("peak course concurrency = %d, want 2..%d", got, config.DefaultWorkerCount)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 7 {
		t.Fatalf("scanCalls = %d, want 7", got)
	}
	if got := atomic.LoadInt32(&sessionCreates); got != config.DefaultWorkerCount {
		t.Fatalf("sessionCreates = %d, want shared default worker pool size %d", got, config.DefaultWorkerCount)
	}
	if got := atomic.LoadInt32(&peakUnits); got <= 1 {
		t.Fatalf("peak units within a non-locked course = %d, want concurrent workers", got)
	}
	if got := atomic.LoadInt32(&peakConcurrentUnits); got <= 1 {
		t.Fatalf("peak units across courses = %d, want concurrent courses", got)
	}
}

func TestRunLockedCourseSwitchesToSerialWorker(t *testing.T) {
	user := configUserForTest()
	var sessionCreates int32
	var courseWorkerCreates int32
	var activeUnits int32
	var peakUnits int32
	var executedUnits int32
	runUnit := func(context.Context, *workerSession) error {
		atomic.AddInt32(&executedUnits, 1)
		current := atomic.AddInt32(&activeUnits, 1)
		for {
			old := atomic.LoadInt32(&peakUnits)
			if current <= old || atomic.CompareAndSwapInt32(&peakUnits, old, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&activeUnits, -1)
		return nil
	}
	act := &XXTActivity{
		User: user,
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "locked", CourseName: "闯关课程", IsStart: true}}, nil
		},
		createWorkerSession: func(_ context.Context, course *aggregation.Course, _ int) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			if course != nil {
				atomic.AddInt32(&courseWorkerCreates, 1)
			}
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(_ context.Context, _ *workerSession, course *aggregation.Course, _ map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			if len(blocked) == 0 {
				return scanResult{
					blocked: []blockedNode{{nodeID: 101, label: "1.2", name: "锁定章节"}},
					units: []taskUnit{
						{Key: "locked-1", Meta: taskMeta{CourseKey: course.Key, CourseName: course.CourseName, Title: "任务点1"}, Run: runUnit},
						{Key: "locked-2", Meta: taskMeta{CourseKey: course.Key, CourseName: course.CourseName, Title: "任务点2"}, Run: runUnit},
					},
				}, nil
			}
			return scanResult{}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	if result := act.Run(context.Background()); result.Err != nil {
		t.Fatalf("Run() error = %v", result.Err)
	}
	if got := atomic.LoadInt32(&courseWorkerCreates); got != 0 {
		t.Fatalf("course worker creations = %d, want 0 extra workers for locked course", got)
	}
	if got := atomic.LoadInt32(&peakUnits); got != 1 {
		t.Fatalf("peak locked-course units = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&executedUnits); got != 2 {
		t.Fatalf("executed locked-course units = %d, want 2", got)
	}
}

func TestRunCustomWorkerCountRunsCoursesConcurrently(t *testing.T) {
	const wantWorkers = 6
	var sessionCreates int32
	var active int32
	var peak int32
	user := configUserForTest()
	user.WorkerCount = wantWorkers
	courseMeeting := newRendezvous(2)
	act := &XXTActivity{
		User: user,
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "1", IsStart: true}, {Key: "2", IsStart: true}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			current := atomic.AddInt32(&active, 1)
			for {
				old := atomic.LoadInt32(&peak)
				if current <= old || atomic.CompareAndSwapInt32(&peak, old, current) {
					break
				}
			}
			courseMeeting.wait()
			atomic.AddInt32(&active, -1)
			return scanResult{}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}
	if result := act.Run(context.Background()); result.Err != nil {
		t.Fatalf("Run() error = %v", result.Err)
	}
	if got := atomic.LoadInt32(&sessionCreates); got != wantWorkers {
		t.Fatalf("sessionCreates = %d, want %d", got, wantWorkers)
	}
	if got := atomic.LoadInt32(&peak); got != 2 {
		t.Fatalf("peak course concurrency = %d, want 2", got)
	}
}

func TestExecuteBatchMediaUsesWorkerPoolCapacity(t *testing.T) {
	for _, workerCount := range []int{1, 10, 50} {
		t.Run(fmt.Sprintf("workers-%d", workerCount), func(t *testing.T) {
			var active int32
			var peak int32
			started := make(chan struct{}, workerCount)
			release := make(chan struct{})
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			workers := make([]*workerSession, workerCount)
			batch := make([]taskUnit, workerCount+1)
			for index := range workers {
				workers[index] = &workerSession{name: fmt.Sprintf("worker-%d", index)}
			}
			for index := range batch {
				batch[index] = taskUnit{Key: fmt.Sprintf("video-%d", index), Serial: true, Run: func(context.Context, *workerSession) error {
					current := atomic.AddInt32(&active, 1)
					for {
						old := atomic.LoadInt32(&peak)
						if current <= old || atomic.CompareAndSwapInt32(&peak, old, current) {
							break
						}
					}
					select {
					case started <- struct{}{}:
					default:
					}
					<-release
					atomic.AddInt32(&active, -1)
					return nil
				}}
			}

			done := make(chan courseRunResult, 1)
			go func() {
				done <- (&XXTActivity{}).executeBatch(context.Background(), workers, batch, batchProgressState{discoveredTotal: len(batch)})
			}()
			for range workerCount {
				select {
				case <-started:
				case <-time.After(time.Second):
					t.Fatalf("%d media workers did not start", workerCount)
				}
			}
			releaseOnce.Do(func() { close(release) })
			result := <-done
			if result.err != nil || atomic.LoadInt32(&peak) != int32(workerCount) {
				t.Fatalf("result=%+v peak=%d, want %d", result, peak, workerCount)
			}
		})
	}
}

func TestExecuteBatchContinuesAfterAutomaticSliderFailure(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	workers := []*workerSession{{name: "worker"}}
	var captchaRuns atomic.Int32
	batch := []taskUnit{
		{
			Key:  "exam-captcha",
			Meta: taskMeta{Kind: "考试", Title: "考试验证码"},
			Run: func(context.Context, *workerSession) error {
				captchaRuns.Add(1)
				return fmt.Errorf("考试%w: 校验未通过", aggregation.ErrSliderCaptchaFailed)
			},
		},
		{Key: "other-work", Run: func(context.Context, *workerSession) error { return nil }},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := act.executeBatch(ctx, workers, batch, batchProgressState{discoveredTotal: len(batch)})
	if result.err != nil || result.completedUnits != 1 || result.failedUnits != 1 {
		t.Fatalf("batch result = %+v, want one failure and one completion without waiting", result)
	}
	if _, exists := result.completed["other-work"]; !exists {
		t.Fatal("other unit did not complete after slider failure")
	}
	if _, exists := result.failed["exam-captcha"]; !exists {
		t.Fatal("slider failure was not recorded")
	}
	if got := result.failureReasons["[考试] 考试验证码"]; !strings.Contains(got, "校验未通过") {
		t.Fatalf("failure reason = %q, want upstream rejection", got)
	}
	if got := captchaRuns.Load(); got != 1 {
		t.Fatalf("captcha runs = %d, want one attempt in batch", got)
	}
}

func TestExecuteBatchClassifiesTerminalAndUnfinishedTasks(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	workers := []*workerSession{{name: "worker"}}
	batch := []taskUnit{
		{
			Key:  "terminal",
			Meta: taskMeta{KnowledgeID: 101},
			Run:  func(context.Context, *workerSession) error { return terminalTaskError(errors.New("terminal")) },
		},
		{
			Key:  "unfinished",
			Meta: taskMeta{KnowledgeID: 102},
			Run:  func(context.Context, *workerSession) error { return unfinishedTaskError(errors.New("unfinished")) },
		},
		{
			Key: "retryable",
			Run: func(context.Context, *workerSession) error { return errors.New("temporary") },
		},
	}

	result := act.executeBatch(context.Background(), workers, batch, batchProgressState{discoveredTotal: len(batch)})
	if _, ok := result.terminalFailed["terminal"]; !ok {
		t.Fatalf("terminalFailed = %v, want terminal", result.terminalFailed)
	}
	if nodeID, ok := result.unfinished["unfinished"]; !ok || nodeID != 102 {
		t.Fatalf("unfinished = %v, want node 102", result.unfinished)
	}
	if _, ok := result.failed["retryable"]; !ok {
		t.Fatalf("failed = %v, want retryable", result.failed)
	}
	if len(result.completed) != 0 {
		t.Fatalf("completed = %v, want empty", result.completed)
	}
}

func TestExecuteChapterTaskPointAcceptsUnconfirmedCompletion(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	executor := newTaskExecutorWithWorkers(act, []*workerSession{{name: "worker"}})
	defer executor.close()

	result := act.executeBatchWithExecutorMode(context.Background(), executor, &aggregation.Course{Key: "class"}, []taskUnit{{
		Key:  "video-unconfirmed",
		Meta: taskMeta{Kind: "视频", Title: "视频"},
		Run: func(context.Context, *workerSession) error {
			return unfinishedTaskError(errors.New("远端状态未确认"))
		},
	}}, batchProgressState{taskPoints: true, discoveredTotal: 1}, false)
	if result.err != nil || len(result.completed) != 1 || len(result.unfinished) != 0 || result.failedUnits != 0 {
		t.Fatalf("result = %+v, want unconfirmed chapter task point counted as completed", result)
	}
}

func TestRunCoursePromotesMissingTargetsAfterCompletePass(t *testing.T) {
	user := configUserForTest()
	user.TaskTargets = []config.TaskTarget{{ClassID: "class", ItemIDs: []string{"already-processed"}}}
	act := &XXTActivity{
		User: user,
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			return scanResult{units: []taskUnit{{
				Key:  "video:class:1:seen",
				Meta: taskMeta{CourseKey: "class", ItemID: "seen", Kind: "视频", Title: "已发现视频"},
				Run:  func(context.Context, *workerSession) error { return nil },
			}}}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "class", CourseName: "课程", IsStart: true})
	if result.err != nil || !result.ok || result.completedUnits != 2 || result.unresolvedUnits != 0 {
		t.Fatalf("result = %+v, want complete pass to promote missing target", result)
	}
}

func TestSubmissionReportsPreserveSafeSummaries(t *testing.T) {
	if got := summarizeRemoteResponse(`{"status":true,"token":"secret-token","cookie":"raw-cookie"}`, nil); got != "成功" {
		t.Fatalf("reportSummary(success) = %q, want 成功", got)
	}
	if got := summarizeRemoteResponse(`{"msg":"提交成功","token":"secret-token"}`, nil); got != "提交成功" {
		t.Fatalf("reportSummary(message) = %q, want 提交成功", got)
	}
	got := summarizeStatusResponse(`{"token":"secret-token"}`, nil, nil)
	if strings.Contains(got, "secret-token") || !strings.Contains(got, "缺少 status") {
		t.Fatalf("statusReportSummary() = %q, want safe missing-status hint", got)
	}
	play, err := decodeMediaProgressResponse(`{"isPassed":true,"OutTimeMsg":"观看时长超过阈值"}`)
	if err != nil {
		t.Fatalf("decodeMediaProgressResponse() error = %v", err)
	}
	if play.IsPassed == nil || !*play.IsPassed || play.OutTimeMsg != "观看时长超过阈值" {
		t.Fatalf("play report = %+v, want passed threshold payload", play)
	}
	if _, err := decodeMediaProgressResponse(`not-json`); err == nil {
		t.Fatal("decodeMediaProgressResponse() error = nil, want invalid json error")
	}

	status, err := decodeTaskStatusResponse(`{"status":false}`)
	if err != nil {
		t.Fatalf("decodeTaskStatusResponse() error = %v", err)
	}
	if status.Status == nil || *status.Status {
		t.Fatalf("status report = %+v, want explicit false", status)
	}
}

func TestAnsweredQuestionSubmissionPolicy(t *testing.T) {
	for _, tc := range []struct {
		mode       int
		wantSubmit bool
	}{
		{0, false}, {1, true},
	} {
		if got := shouldSubmitAnsweredQuestion(tc.mode); got != tc.wantSubmit {
			t.Errorf("mode=%d: submit=%t, want %t", tc.mode, got, tc.wantSubmit)
		}
	}
}

func TestRemovedSubmitStrategyDoesNotExecute(t *testing.T) {
	for _, field := range []string{"workAutoSubmit", "examAutoSubmit"} {
		act := &XXTActivity{User: configUserForTest()}
		if field == "workAutoSubmit" {
			act.User.CoursesCustom.WorkAutoSubmit = 2
		} else {
			act.User.CoursesCustom.ExamAutoSubmit = 2
		}
		remoteCalls := 0
		act.pullCourses = func(context.Context) ([]aggregation.Course, error) {
			remoteCalls++
			return nil, nil
		}
		if result := act.Run(context.Background()); result.Err == nil || !strings.Contains(result.Err.Error(), field) {
			t.Fatalf("Run() = %+v, want removed strategy rejection", result)
		}
		if err := act.executeCourseWork(context.Background(), nil, nil, nil); err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("executeCourseWork() = %v, want rejection before remote work", err)
		}
		if err := act.executeExam(context.Background(), nil, nil, nil); err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("executeExam() = %v, want rejection before remote work", err)
		}
		if remoteCalls != 0 {
			t.Fatal("invalid strategy triggered remote calls")
		}
	}
}

func TestCourseSettingsDoesNotApplyOtherClassByName(t *testing.T) {
	act := &XXTActivity{User: config.User{CoursesCustom: config.CoursesCustom{
		CoursesSettings: []config.CoursesSettings{
			{ClassID: "class-other", Name: "课程 A", ExcludeExams: []string{"考试 A"}},
		},
	}}}
	course := &aggregation.Course{Key: "class-current", CourseName: "课程 A"}
	if !act.courseSettings(course).allowsExam("考试 A") {
		t.Fatal("another class must not filter the current class by matching name")
	}
	act.User.CoursesCustom.CoursesSettings = append(act.User.CoursesCustom.CoursesSettings,
		config.CoursesSettings{Name: "课程 A", ExcludeExams: []string{"旧考试"}},
	)
	if !act.courseSettings(course).allowsExam("旧考试") {
		t.Fatal("name-only settings must not identify a class")
	}
	act.User.CoursesCustom.CoursesSettings = append(act.User.CoursesCustom.CoursesSettings,
		config.CoursesSettings{ClassID: course.Key, ExcludeExams: []string{"当前考试"}},
	)
	settings := act.courseSettings(course)
	if settings.allowsExam("当前考试") || !settings.allowsExam("旧考试") {
		t.Fatal("matching class ID must take precedence over name-only settings")
	}
}

func TestTaskExecutionSettingsGuardWrites(t *testing.T) {
	act := &XXTActivity{User: config.User{TaskKind: config.TaskKindTaskPoints}}
	if !act.chapterTestEnabled() || act.courseWorkEnabled() {
		t.Fatal("task_points must enable chapter tests and leave standalone course work disabled")
	}
	act.User.TaskKind = config.TaskKindWorks
	if act.chapterTestEnabled() || !act.courseWorkEnabled() {
		t.Fatal("works must enable standalone course work only")
	}
	act.User.TaskKind = config.TaskKindExams
	if act.chapterTestEnabled() || act.courseWorkEnabled() || !act.examEnabled() {
		t.Fatal("exams must enable standalone exams only")
	}
	act.User.CoursesCustom.ExamAutoSubmit = 1
	if got := act.workAutoSubmit(); got != 0 {
		t.Fatalf("examAutoSubmit must not enable course work submission: %d", got)
	}
	act.User.CoursesCustom.WorkAutoSubmit = 1
	if got := act.workAutoSubmit(); got != 1 {
		t.Fatalf("workAutoSubmit = %d, want 1", got)
	}
}

func TestRunCourseReusesWorkerSessionsAndContinuesOnTaskFailure(t *testing.T) {
	var sessionCreates int32
	var examRuns int32
	var logsMu sync.Mutex
	var logs []string

	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			return scanResult{
				units: []taskUnit{
					{
						Key: "ok",
						Meta: taskMeta{
							CourseName:     course.CourseName,
							KnowledgeLabel: "1",
							KnowledgeName:  "章节",
							Kind:           "视频",
							Title:          "成功任务",
						},
						Run: func(ctx context.Context, worker *workerSession) error { return nil },
					},
					{
						Key: "bad",
						Meta: taskMeta{
							CourseName:     course.CourseName,
							KnowledgeLabel: "1",
							KnowledgeName:  "章节",
							Kind:           "视频",
							Title:          "失败任务",
						},
						Run: func(ctx context.Context, worker *workerSession) error { return errors.New("boom") },
					},
				},
			}, nil
		},
		runCourseExams: func(ctx context.Context, session *workerSession, course *aggregation.Course) error {
			atomic.AddInt32(&examRuns, 1)
			return nil
		},
	}
	act.SetLogger(func(line string) {
		logsMu.Lock()
		defer logsMu.Unlock()
		logs = append(logs, line)
	})

	course := &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true}
	result := act.runCourse(context.Background(), course)
	if result.err != nil {
		t.Fatalf("runCourse() error = %v", result.err)
	}
	if result.failedUnits != 1 {
		t.Fatalf("failedUnits = %d, want 1", result.failedUnits)
	}
	if result.unfinishedUnits != 0 {
		t.Fatalf("unfinishedUnits = %d, want 0", result.unfinishedUnits)
	}
	if got := atomic.LoadInt32(&sessionCreates); got != config.DefaultWorkerCount {
		t.Fatalf("sessionCreates = %d, want %d", got, config.DefaultWorkerCount)
	}
	if got := atomic.LoadInt32(&examRuns); got != 0 {
		t.Fatalf("examRuns = %d, want 0 for task_points", got)
	}
	if !containsLogLine(logs, "执行失败: boom") {
		t.Fatalf("logs = %v, want failure log", logs)
	}
}

func TestExecuteBatchSerialWithExecutorRunsOneUnitAtATime(t *testing.T) {
	var active, maxActive int32
	units := make([]taskUnit, 2)
	for i := range units {
		units[i] = taskUnit{
			Key: fmt.Sprintf("work-%d", i),
			Run: func(context.Context, *workerSession) error {
				current := atomic.AddInt32(&active, 1)
				for {
					observed := atomic.LoadInt32(&maxActive)
					if current <= observed || atomic.CompareAndSwapInt32(&maxActive, observed, current) {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
				atomic.AddInt32(&active, -1)
				return nil
			},
		}
	}

	activity := &XXTActivity{User: configUserForTest()}
	executor := newTaskExecutorWithWorkers(activity, []*workerSession{{}, {}})
	defer executor.close()
	result := activity.executeBatchSerialWithExecutor(context.Background(), executor, &aggregation.Course{Key: "class-1"}, units, batchProgressState{})
	if result.err != nil || len(result.completed) != len(units) {
		t.Fatalf("result = %+v, want all units completed", result)
	}
	if got := atomic.LoadInt32(&maxActive); got != 1 {
		t.Fatalf("max concurrent units = %d, want 1", got)
	}
}

func TestRunCourseDoesNotRedoUnconfirmedTaskPoint(t *testing.T) {
	var scanCalls, runCalls int32
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			atomic.AddInt32(&scanCalls, 1)
			return scanResult{
				units: []taskUnit{{
					Key:  "work",
					Meta: taskMeta{KnowledgeID: 101, Kind: "作业"},
					Run: func(context.Context, *workerSession) error {
						atomic.AddInt32(&runCalls, 1)
						return unfinishedTaskError(errors.New("not synced"))
					},
				}},
				blocked: []blockedNode{{nodeID: 102}},
			}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true})
	if result.err != nil || result.ok || result.unfinishedUnits != 0 || result.unresolvedUnits != 1 {
		t.Fatalf("runCourse() = %+v, want unconfirmed task point completed and blocked chapter preserved", result)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 2 {
		t.Fatalf("scanCalls = %d, want one initial scan and one blocked-node rescan", got)
	}
	if got := atomic.LoadInt32(&runCalls); got != 1 {
		t.Fatalf("runCalls = %d, want 1", got)
	}
}

func TestRunCourseSucceedsWhenOnlyBlockedChaptersRemain(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			return scanResult{blocked: []blockedNode{{nodeID: 102, status: "close", unavailablePoints: 3}}}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true})
	if result.err != nil || !result.ok || result.unresolvedUnits != 0 || result.deferredUnits != 3 {
		t.Fatalf("runCourse() = %+v, want success with 3 deferred points and no unresolved units", result)
	}
}

func TestRunCourseDefersChapterNotOpenedTaskPoints(t *testing.T) {
	var runs atomic.Int32
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			units := []taskUnit{{Key: "available", Run: func(context.Context, *workerSession) error {
				runs.Add(1)
				return nil
			}}}
			for i := 0; i < 3; i++ {
				key := fmt.Sprintf("locked-%d", i)
				units = append(units, taskUnit{Key: key, Meta: taskMeta{Kind: "文档"}, Run: func(context.Context, *workerSession) error {
					runs.Add(1)
					return aggregation.ChapterNotOpened{}
				}})
			}
			return scanResult{units: units}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true})
	if result.err != nil || !result.ok || result.completedUnits != 1 || result.failedUnits != 0 || result.deferredUnits != 3 {
		t.Fatalf("runCourse() = %+v, want one completed unit and 3 deferred locked units", result)
	}
	if got := runs.Load(); got != 4 {
		t.Fatalf("runs = %d, want each unit executed once", got)
	}
}

func TestRunCourseDoesNotRetryTerminalTask(t *testing.T) {
	var scanCalls, runCalls int32
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			atomic.AddInt32(&scanCalls, 1)
			return scanResult{
				units: []taskUnit{{
					Key: "video",
					Run: func(context.Context, *workerSession) error {
						atomic.AddInt32(&runCalls, 1)
						return terminalTaskError(errors.New("terminal"))
					},
				}},
				blocked: []blockedNode{{nodeID: 102}},
			}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true})
	if result.failedUnits != 1 || result.ok {
		t.Fatalf("runCourse() = %+v, want one terminal failure", result)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 1 {
		t.Fatalf("scanCalls = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&runCalls); got != 1 {
		t.Fatalf("runCalls = %d, want 1", got)
	}
}

func TestRunCourseAggregatesTaskPointAndExamFailures(t *testing.T) {
	var runs, scans atomic.Int32
	var updatesMu sync.Mutex
	var updates []ProgressUpdate
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			scans.Add(1)
			units := []taskUnit{
				{Key: "video", Meta: taskMeta{KnowledgeID: 101}},
				{Key: "work", Meta: taskMeta{KnowledgeID: 999}},
				{Key: "read-time", Meta: taskMeta{KnowledgeID: 101}},
			}
			for i := range units {
				units[i].Run = func(context.Context, *workerSession) error {
					runs.Add(1)
					return terminalTaskError(errors.New("submit response unavailable"))
				}
			}
			return scanResult{units: units}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return errors.New("exam failed") },
	}
	act.SetProgressReporter(func(update ProgressUpdate) {
		updatesMu.Lock()
		defer updatesMu.Unlock()
		updates = append(updates, update)
	})
	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", IsStart: true})
	if result.err != nil || result.failedUnits != 3 || len(result.completed) != 0 || result.unconfirmedCourses != 0 || result.ok {
		t.Fatalf("result = %+v, want task point and exam failures preserved", result)
	}
	if scans.Load() != 1 || runs.Load() != 3 {
		t.Fatalf("scans = %d, runs = %d, want one scan and three task executions", scans.Load(), runs.Load())
	}
	updatesMu.Lock()
	defer updatesMu.Unlock()
	if len(updates) == 0 {
		t.Fatal("task failure progress was not reported")
	}
	last := updates[len(updates)-1]
	if last.TotalUnits != 3 || last.FailedUnits != 3 || last.CompletedUnits != 0 {
		t.Fatalf("last progress = %+v, want total 3 and failed 3", last)
	}
}

func TestRunCourseReturnsScanError(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			return scanResult{}, errors.New("scan failed")
		},
	}

	course := &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true}
	if result := act.runCourse(context.Background(), course); result.err == nil || !strings.Contains(result.err.Error(), "scan failed") {
		t.Fatalf("runCourse() error = %v, want scan failed", result.err)
	}
}

func TestRunContinuesWhenOneCourseScanFails(t *testing.T) {
	var scanCalls int32
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(ctx context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{
				{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true},
				{Key: "2", CourseID: "2", CourseName: "课程B", IsStart: true},
			}, nil
		},
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			atomic.AddInt32(&scanCalls, 1)
			if course.Key == "1" {
				return scanResult{}, errors.New("scan failed")
			}
			return scanResult{}, nil
		},
		runCourseExams: func(ctx context.Context, session *workerSession, course *aggregation.Course) error {
			return nil
		},
	}

	if result := act.Run(context.Background()); result.Err != nil {
		t.Fatalf("Run() error = %v, want nil", result.Err)
	} else if result.FailedCourses != 1 {
		t.Fatalf("FailedCourses = %d, want 1", result.FailedCourses)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 2 {
		t.Fatalf("scanCalls = %d, want 2", got)
	}
}

func TestRunCourseContinuesAfterScanFailureWithCompletedUnits(t *testing.T) {
	var scanCount int
	var runCalled bool

	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			scanCount++
			if scanCount == 1 {
				unit := taskUnit{
					Key:  "unit1",
					Meta: taskMeta{CourseKey: "1", CourseName: "课程A", Title: "视频1"},
					Run: func(ctx context.Context, ws *workerSession) error {
						runCalled = true
						return nil
					},
				}
				return scanResult{
					units:   []taskUnit{unit},
					blocked: []blockedNode{{nodeID: 1, label: "blocked1"}},
				}, nil
			}
			return scanResult{}, errors.New("HTTP 403: 学习通风控")
		},
	}

	course := &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true}
	result := act.runCourse(context.Background(), course)

	if result.err != nil {
		t.Fatalf("runCourse() error = %v, want nil", result.err)
	}
	if !runCalled {
		t.Fatal("task unit Run was not called")
	}
	if result.completedUnits != 1 || result.ok || result.unresolvedUnits != 2 {
		t.Fatalf("result = %+v, want one completed, one blocked and one unresolved scan", result)
	}
	if scanCount != 2 {
		t.Fatalf("scanCount = %d, want 2", scanCount)
	}
}

func TestRunCourseSuccessDoesNotDependOnCompletionVerification(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			return scanResult{units: []taskUnit{{
				Key:  "unit1",
				Meta: taskMeta{CourseKey: "1", CourseName: "课程A", Title: "视频1"},
				Run:  func(context.Context, *workerSession) error { return nil },
			}}}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
		runCourseWork: func(_ context.Context, _ *workerSession, _ *aggregation.Course, state runProgressState) runProgressState {
			return state
		},
	}

	result := act.runCourse(context.Background(), &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true})
	if result.err != nil || !result.ok || result.completedUnits != 1 {
		t.Fatalf("result = %+v, want success without verification", result)
	}
}

func TestRunDefersEmptyChapterRetryUntilOtherCoursesFinishAndUsesFreshWorker(t *testing.T) {
	var courseAScans int32
	var courseBFinished int32
	var freshWorkerUsed int32
	var catalogPulls int32

	courses := []aggregation.Course{
		{Key: "1", CourseID: "11", CourseName: "课程A", Cpi: 101, IsStart: true},
		{Key: "2", CourseID: "22", CourseName: "课程B", Cpi: 202, IsStart: true},
	}
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			atomic.AddInt32(&catalogPulls, 1)
			return append([]aggregation.Course(nil), courses...), nil
		},
		createWorkerSession: func(_ context.Context, _ *aggregation.Course, workerIndex int) (*workerSession, error) {
			name := fmt.Sprintf("worker-%d", workerIndex)
			if workerIndex == -1 {
				name = "fresh-worker"
			}
			return &workerSession{name: name}, nil
		},
		scanCourse: func(_ context.Context, session *workerSession, course *aggregation.Course, _ map[string]struct{}, _ []blockedNode) (scanResult, error) {
			if course.Key == "2" {
				time.Sleep(20 * time.Millisecond)
				atomic.StoreInt32(&courseBFinished, 1)
				return scanResult{}, nil
			}
			if atomic.AddInt32(&courseAScans, 1) == 1 {
				return scanResult{}, errors.New("课程章节响应缺少 data")
			}
			if atomic.LoadInt32(&courseBFinished) != 1 {
				return scanResult{}, errors.New("课程A在课程B结束前重试")
			}
			if session.name != "fresh-worker" {
				return scanResult{}, fmt.Errorf("重试 worker = %q", session.name)
			}
			atomic.StoreInt32(&freshWorkerUsed, 1)
			return scanResult{}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.Run(context.Background())
	if result.Err != nil || result.FailedCourses != 0 || result.CompletedCourses != 2 {
		t.Fatalf("Run() = %+v, want both courses completed", result)
	}
	if atomic.LoadInt32(&courseAScans) != 2 || atomic.LoadInt32(&freshWorkerUsed) != 1 {
		t.Fatalf("course A scans = %d, fresh worker used = %d", courseAScans, freshWorkerUsed)
	}
	if atomic.LoadInt32(&catalogPulls) != 2 {
		t.Fatalf("catalog pulls = %d, want initial and deferred refresh", catalogPulls)
	}
}

func TestRunMarksScanUnavailableAfterRetryAsUnconfirmed(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "1", CourseID: "11", CourseName: "课程A", Cpi: 101, IsStart: true}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error) {
			return scanResult{}, errors.New("课程章节响应缺少 data")
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error { return nil },
	}

	result := act.Run(context.Background())
	if result.Err != nil || result.FailedCourses != 0 || result.UnconfirmedCourses != 1 {
		t.Fatalf("Run() = %+v, want one unconfirmed course and no failed course", result)
	}
}

func TestRunCancelsOtherCoursesOnTaskInterruption(t *testing.T) {
	t.Skip("proxy endpoint outage interruption removed with proxy layer")
}

func testRunCancelsOtherCourses(t *testing.T, reason error) {
	t.Helper()
	var interrupted int32
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{
				{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true},
				{Key: "2", CourseID: "2", CourseName: "课程B", IsStart: true},
			}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course, int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(_ context.Context, _ *workerSession, course *aggregation.Course, _ map[string]struct{}, _ []blockedNode) (scanResult, error) {
			return scanResult{units: []taskUnit{{
				Key:  "interrupt-" + course.Key,
				Meta: taskMeta{CourseKey: course.Key, CourseName: course.CourseName},
				Run: func(ctx context.Context, _ *workerSession) error {
					if atomic.CompareAndSwapInt32(&interrupted, 0, 1) {
						return reason
					}
					<-ctx.Done()
					return ctx.Err()
				},
			}}}, nil
		},
		runCourseExams: func(context.Context, *workerSession, *aggregation.Course) error {
			return nil
		},
	}

	done := make(chan RunSummary, 1)
	go func() { done <- act.Run(context.Background()) }()
	select {
	case result := <-done:
		if !errors.Is(result.Err, reason) {
			t.Fatalf("Run() error = %v, want %v", result.Err, reason)
		}
	case <-time.After(time.Second):
		t.Fatal("Run() did not cancel other courses after a task interruption")
	}
}

func TestRunReturnsErrorWhenAllCoursesFail(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(ctx context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{
				{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true},
			}, nil
		},
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			return scanResult{}, errors.New("scan failed")
		},
	}

	if result := act.Run(context.Background()); result.Err == nil || !strings.Contains(result.Err.Error(), "scan failed") {
		t.Fatalf("Run() error = %v, want scan failed", result.Err)
	}
}

func TestRunConvertsCoursePanicToError(t *testing.T) {
	act := &XXTActivity{
		User: configUserForTest(),
		pullCourses: func(ctx context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{
				{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true},
			}, nil
		},
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			panic("scan boom")
		},
	}

	if result := act.Run(context.Background()); result.Err == nil || !strings.Contains(result.Err.Error(), "scan boom") {
		t.Fatalf("Run() error = %v, want panic message", result.Err)
	}
}

func TestRunCourseRescansBlockedNodes(t *testing.T) {
	var scanCalls int32
	var runCount int32

	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			call := atomic.AddInt32(&scanCalls, 1)
			unit := taskUnit{
				Key: "same-task",
				Meta: taskMeta{
					CourseName:     course.CourseName,
					KnowledgeLabel: "1",
					KnowledgeName:  "章节",
					Kind:           "视频",
					Title:          "任务",
				},
				Run: func(ctx context.Context, worker *workerSession) error {
					atomic.AddInt32(&runCount, 1)
					return nil
				},
			}
			if call == 1 {
				return scanResult{units: []taskUnit{unit}, blocked: []blockedNode{{nodeID: 1}}}, nil
			}
			return scanResult{units: []taskUnit{unit}}, nil
		},
		runCourseExams: func(ctx context.Context, session *workerSession, course *aggregation.Course) error {
			return nil
		},
	}

	course := &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true}
	if result := act.runCourse(context.Background(), course); result.err != nil {
		t.Fatalf("runCourse() error = %v", result.err)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 2 {
		t.Fatalf("scanCalls = %d, want 2 with blocked rescan", got)
	}
	if got := atomic.LoadInt32(&runCount); got != 1 {
		t.Fatalf("runCount = %d, want 1", got)
	}
}

func TestRunCourseRetriesFailedTaskAfterScan(t *testing.T) {
	var scanCalls int32
	var runCount int32

	act := &XXTActivity{
		User: configUserForTest(),
		createWorkerSession: func(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
			return &workerSession{name: "worker"}, nil
		},
		scanCourse: func(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (scanResult, error) {
			atomic.AddInt32(&scanCalls, 1)
			unit := taskUnit{
				Key: "retry-task",
				Meta: taskMeta{
					CourseName:     course.CourseName,
					KnowledgeLabel: "1",
					KnowledgeName:  "章节",
					Kind:           "视频",
					Title:          "任务",
				},
				Run: func(ctx context.Context, worker *workerSession) error {
					if atomic.AddInt32(&runCount, 1) == 1 {
						return errors.New("temporary")
					}
					return nil
				},
			}
			return scanResult{units: []taskUnit{unit}}, nil
		},
		runCourseExams: func(ctx context.Context, session *workerSession, course *aggregation.Course) error {
			return nil
		},
	}

	course := &aggregation.Course{Key: "1", CourseID: "1", CourseName: "课程A", IsStart: true}
	result := act.runCourse(context.Background(), course)
	if result.err != nil {
		t.Fatalf("runCourse() error = %v", result.err)
	}
	if result.failedUnits != 0 {
		t.Fatalf("failedUnits = %d, want 0 after retry", result.failedUnits)
	}
	if got := atomic.LoadInt32(&runCount); got != 2 {
		t.Fatalf("runCount = %d, want 2", got)
	}
	if got := atomic.LoadInt32(&scanCalls); got != 2 {
		t.Fatalf("scanCalls = %d, want 2", got)
	}
}

func TestExecuteBatchStopsOnContextCancel(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	workers := []*workerSession{{name: "worker"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	batch := []taskUnit{
		{
			Key: "task",
			Meta: taskMeta{
				CourseName:     "课程A",
				KnowledgeLabel: "1",
				KnowledgeName:  "章节",
				Kind:           "直播",
				Title:          "标题",
			},
			Run: func(ctx context.Context, worker *workerSession) error {
				<-ctx.Done()
				return ctx.Err()
			},
		},
	}

	if result := act.executeBatch(ctx, workers, batch, batchProgressState{courseName: "课程A", discoveredTotal: len(batch)}); !errors.Is(result.err, context.Canceled) {
		t.Fatalf("executeBatch() error = %v, want context canceled", result.err)
	}
}

func TestExecuteBatchLogsTaskPanicAndContinues(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	var logsMu sync.Mutex
	var logs []string
	act.SetLogger(func(line string) {
		logsMu.Lock()
		defer logsMu.Unlock()
		logs = append(logs, line)
	})

	workers := []*workerSession{{name: "worker"}}
	batch := []taskUnit{
		{
			Key: "panic-task",
			Meta: taskMeta{
				CourseName:     "课程A",
				KnowledgeLabel: "1",
				KnowledgeName:  "章节",
				Kind:           "视频",
				Title:          "标题",
			},
			Run: func(ctx context.Context, worker *workerSession) error {
				panic("unit boom")
			},
		},
		{Key: "after-panic", Run: func(context.Context, *workerSession) error { return nil }},
	}

	result := act.executeBatch(context.Background(), workers, batch, batchProgressState{courseName: "课程A", discoveredTotal: len(batch)})
	if result.err != nil {
		t.Fatalf("executeBatch() error = %v, want nil", result.err)
	}
	if result.failedUnits != 1 {
		t.Fatalf("failedUnits = %d, want 1", result.failedUnits)
	}
	if _, ok := result.completed["after-panic"]; !ok || result.completedUnits != 1 {
		t.Fatalf("result = %+v, want later task completed after panic", result)
	}
	if !containsLogLine(logs, "执行异常: unit boom") {
		t.Fatalf("logs = %v, want panic log", logs)
	}
}

func TestExecuteBatchReportsIncrementalProgress(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	var updatesMu sync.Mutex
	var updates []ProgressUpdate
	act.SetProgressReporter(func(update ProgressUpdate) {
		updatesMu.Lock()
		defer updatesMu.Unlock()
		updates = append(updates, update)
	})

	workers := []*workerSession{{name: "worker"}}
	batch := []taskUnit{
		{
			Key: "task-1",
			Meta: taskMeta{
				CourseName:     "课程A",
				KnowledgeLabel: "1",
				KnowledgeName:  "章节一",
				Kind:           "作业",
				Title:          "前测",
			},
			Run: func(ctx context.Context, worker *workerSession) error { return nil },
		},
		{
			Key: "task-2",
			Meta: taskMeta{
				CourseName:     "课程A",
				KnowledgeLabel: "2",
				KnowledgeName:  "章节二",
				Kind:           "作业",
				Title:          "后测",
			},
			Run: func(ctx context.Context, worker *workerSession) error { return errors.New("boom") },
		},
	}

	result := act.executeBatch(context.Background(), workers, batch, batchProgressState{
		courseName:      "课程A",
		discoveredTotal: 4,
		completedBefore: 1,
		failedBefore:    0,
	})
	if result.err != nil {
		t.Fatalf("executeBatch() error = %v, want nil", result.err)
	}
	updatesMu.Lock()
	defer updatesMu.Unlock()
	if len(updates) < 4 {
		t.Fatalf("progress updates = %d, want at least 4", len(updates))
	}
	last := updates[len(updates)-1]
	if last.CompletedUnits != 2 || last.FailedUnits != 1 || last.TotalUnits != 4 {
		t.Fatalf("last progress = %+v, want completed 2 failed 1 total 4", last)
	}
	if !strings.HasPrefix(last.Message, "批次完成，部分失败:") {
		t.Fatalf("last message = %q, want batch failure details", last.Message)
	}
}

func TestHandleCompletedNodeOutOfRangeDoesNotSkip(t *testing.T) {
	act := &XXTActivity{User: configUserForTest()}
	if got, err := act.handleCompletedNode(context.Background(), &aggregation.Course{}, &workerSession{}, aggregation.ChapterList{}, 1, 1, 1); got || err != nil {
		t.Fatal("handleCompletedNode() = true, want false")
	}
}

func TestIsEmptyChapterErr(t *testing.T) {
	for _, message := range []string{
		"课程章节数据异常: runtime error: index out of range [0] with length 0",
		"课程章节为空",
	} {
		if !isEmptyChapterErr(errors.New(message)) {
			t.Fatalf("isEmptyChapterErr(%q) = false, want true", message)
		}
	}
	if isEmptyChapterErr(errors.New("普通错误")) {
		t.Fatal("isEmptyChapterErr(普通错误) = true, want false")
	}
}

func TestBlockedNodeErrRecognizesChapterNotOpened(t *testing.T) {
	if !isBlockedNodeErr(errors.New("章节未开放")) {
		t.Fatal("isBlockedNodeErr() = false, want true")
	}
	if isBlockedNodeErr(errors.New("普通错误")) {
		t.Fatal("isBlockedNodeErr(普通错误) = true, want false")
	}
}

func TestChapterTitleHandlesOutOfRange(t *testing.T) {
	action := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{Label: "1", Name: "章节一"}},
	}
	label, name := chapterTitle(action, 1)
	if label != "" || name != "" {
		t.Fatalf("chapterTitle(out of range) = (%q, %q), want empty", label, name)
	}
	label, name = chapterTitle(action, 0)
	if label != "1" || name != "章节一" {
		t.Fatalf("chapterTitle(valid) = (%q, %q), want chapter title", label, name)
	}
}

func TestSafeScanNodeConvertsPanicToUnresolvedNode(t *testing.T) {
	var logsMu sync.Mutex
	var logs []string
	act := &XXTActivity{User: configUserForTest()}
	act.SetLogger(func(line string) {
		logsMu.Lock()
		defer logsMu.Unlock()
		logs = append(logs, line)
	})
	act.scanNode = func(ctx context.Context, session *workerSession, course *aggregation.Course, action aggregation.ChapterList, pointAction aggregation.ChapterList, nodes []int, index int, classID int, courseID int, completed map[string]struct{}) ([]taskUnit, bool, map[string]struct{}, error) {
		panic("index out of range [0] with length 0")
	}
	action := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 1, Label: "1", Name: "章节一"}},
	}

	units, blocked, unresolved, scanErr := act.safeScanNode(
		context.Background(),
		&workerSession{},
		&aggregation.Course{CourseName: "课程A"},
		action,
		action,
		[]int{1},
		0,
		1,
		1,
		map[string]struct{}{},
	)
	if scanErr != nil {
		t.Fatal(scanErr)
	}
	if len(units) != 0 || blocked || len(unresolved) != 1 {
		t.Fatalf("safeScanNode() = (%v, %t, %v), want unresolved node", units, blocked, unresolved)
	}
	if _, ok := unresolved[scanIssueKey(&aggregation.Course{CourseName: "课程A"}, 0, "scan_error", 1, 0)]; !ok {
		t.Fatalf("unresolved = %v, want real knowledge ID", unresolved)
	}
	if !containsLogLine(logs, "章节扫描异常 scan_error") {
		t.Fatalf("logs = %v, want unresolved node log", logs)
	}
}

func TestDecodeChapterPointStatusAcceptsStringWrappedPoint(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":"{\"clickcount\":1,\"finishcount\":2,\"totalcount\":3,\"openlock\":0,\"unfinishcount\":1}"}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	point := got["123"]
	if point.FinishCount != 2 || point.TotalCount != 3 || point.UnFinishCount != 1 {
		t.Fatalf("decodeChapterPointStatus() = %+v, want parsed point", point)
	}
}

func TestDecodeChapterPointStatusSkipsEmptyStringPoint(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":"","124":{"finishcount":1,"totalcount":1},"125":"未开放","126":null}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	if _, ok := got["123"]; ok {
		t.Fatal("decodeChapterPointStatus() kept empty string point")
	}
	if _, ok := got["125"]; ok {
		t.Fatal("decodeChapterPointStatus() kept plain string point")
	}
	if _, ok := got["126"]; ok {
		t.Fatal("decodeChapterPointStatus() kept null point")
	}
	if got["124"].FinishCount != 1 {
		t.Fatalf("decodeChapterPointStatus() = %+v, want object point", got["124"])
	}
}

func TestDecodeChapterPointStatusAcceptsEmptyObject(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":{}}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	if _, ok := got["123"]; !ok {
		t.Fatal("decodeChapterPointStatus() skipped empty object, want zero-value point")
	}
}

func TestBuildBlockedNodeOnlyMarksClosedChapterPoints(t *testing.T) {
	action := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{
			{ID: 1, Label: "1.1", Name: "关闭章节", Status: "close"},
			{ID: 2, Label: "1.2", Name: "开放章节", Status: "open"},
		},
	}
	pointAction := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{
			{ID: 1, PointTotal: 3, PointFinished: 1},
			{ID: 2, PointTotal: 4, PointFinished: 1},
		},
	}

	closed := buildBlockedNode(action, pointAction, 0, 1)
	if closed.unavailablePoints != 2 {
		t.Fatalf("buildBlockedNode(close).unavailablePoints = %d, want 2", closed.unavailablePoints)
	}

	open := buildBlockedNode(action, pointAction, 1, 2)
	if open.unavailablePoints != 0 {
		t.Fatalf("buildBlockedNode(open).unavailablePoints = %d, want 0", open.unavailablePoints)
	}
}

func TestApplyChapterPointStatusUsesUnfinishedWhenTotalMissing(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123}},
	}
	points := map[string]chapterPointStatus{
		"123": {FinishCount: 1, TotalCount: 0, UnFinishCount: 2},
	}

	applyChapterPointStatus(&chapters, points)
	got := chapters.Knowledge[0]
	if got.PointTotal != 3 || got.PointFinished != 1 {
		t.Fatalf("applyChapterPointStatus() = total %d finished %d, want 3/1", got.PointTotal, got.PointFinished)
	}
}

func TestApplyChapterPointStatusDoesNotMarkEqualFinishedAndUnfinishedAsComplete(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123}},
	}
	points := map[string]chapterPointStatus{
		"123": {FinishCount: 1, UnFinishCount: 1},
	}

	applyChapterPointStatus(&chapters, points)
	got := chapters.Knowledge[0]
	if got.PointTotal != 2 || got.PointFinished != 1 {
		t.Fatalf("applyChapterPointStatus() = total %d finished %d, want 2/1", got.PointTotal, got.PointFinished)
	}
}

func TestApplyChapterPointStatusKeepsMissingNodeUntouched(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123, PointTotal: 5, PointFinished: 4}},
	}

	applyChapterPointStatus(&chapters, map[string]chapterPointStatus{})
	got := chapters.Knowledge[0]
	if got.PointTotal != 5 || got.PointFinished != 4 {
		t.Fatalf("applyChapterPointStatus() changed missing node to %d/%d, want 5/4", got.PointTotal, got.PointFinished)
	}
}

func TestMediaTaskKindDistinguishesAudio(t *testing.T) {
	audio := xuexitongApi.VideoPoint{Type: xuexitongApi.InsertAudio}
	video := xuexitongApi.VideoPoint{Type: xuexitongApi.Video}

	if got := mediaTaskKind(audio); got != "音频" {
		t.Fatalf("mediaTaskKind(audio) = %q, want 音频", got)
	}
	if got := mediaTaskKeyKind(audio); got != "audio" {
		t.Fatalf("mediaTaskKeyKind(audio) = %q, want audio", got)
	}
	if got := mediaTaskKind(video); got != "视频" {
		t.Fatalf("mediaTaskKind(video) = %q, want 视频", got)
	}
	if got := mediaTaskKeyKind(video); got != "video" {
		t.Fatalf("mediaTaskKeyKind(video) = %q, want video", got)
	}
}

func TestDecodeSubmitSuccessRequiresSuccessfulBoolean(t *testing.T) {
	if ok, err := decodeSubmitSuccess(`{"status":true}`); err != nil || !ok {
		t.Fatalf("decodeSubmitSuccess(success) = (%t, %v), want true nil", ok, err)
	}
	if ok, err := decodeSubmitSuccess(`{"status":false}`); err != nil || ok {
		t.Fatalf("decodeSubmitSuccess(failure) = (%t, %v), want false nil", ok, err)
	}
	if _, err := decodeSubmitSuccess(`{"msg":"提交成功"}`); err == nil {
		t.Fatal("decodeSubmitSuccess(missing status) error = nil, want error")
	}
	if _, err := decodeSubmitSuccess(``); err == nil {
		t.Fatal("decodeSubmitSuccess(empty) error = nil, want error")
	}
}

func TestDecodeSubmitSuccessAcceptsMessageSuccessWhenAllowed(t *testing.T) {
	for _, report := range []string{
		`{"msg":"success!"}`,
		`{"message":"保存成功"}`,
	} {
		ok, err := decodeSubmitSuccess(report, true)
		if err != nil || !ok {
			t.Fatalf("decodeSubmitSuccess(%s, true) = (%t, %v), want true nil", report, ok, err)
		}
	}
	if _, err := decodeSubmitSuccess(`{"msg":"success!"}`); err == nil {
		t.Fatal("decodeSubmitSuccess(message success without allow) error = nil, want error")
	}
}

func TestDecodeSubmitSuccessAcceptsAlternateSuccessFields(t *testing.T) {
	for _, report := range []string{
		`{"success":true}`,
		`{"isPassed":true}`,
		`{"result":true}`,
	} {
		ok, err := decodeSubmitSuccess(report)
		if err != nil || !ok {
			t.Fatalf("decodeSubmitSuccess(%s) = (%t, %v), want true nil", report, ok, err)
		}
	}
}

func TestValidateRemoteQuestionTotalCapsAt300(t *testing.T) {
	if err := validateRemoteQuestionTotal("考试", 300); err != nil {
		t.Fatalf("validateRemoteQuestionTotal(300) error = %v", err)
	}
	if err := validateRemoteQuestionTotal("考试", 301); err == nil {
		t.Fatal("validateRemoteQuestionTotal(301) error = nil, want capped")
	}
}

func TestHasUnansweredChapterQuestionCoversQuestionTypes(t *testing.T) {
	if !hasUnansweredChapterQuestion(&xuexitongApi.Question{
		Choice: []xuexitongApi.ChoiceQue{{Answers: []string{" "}}},
	}) {
		t.Fatal("hasUnansweredChapterQuestion(blank choice answer) = false, want true")
	}
	if hasUnansweredChapterQuestion(&xuexitongApi.Question{
		Fill: []xuexitongApi.FillQue{{OpFromAnswer: []string{"答案"}}},
	}) {
		t.Fatal("hasUnansweredChapterQuestion(answered fill) = true, want false")
	}
	if !hasUnansweredChapterQuestion(&xuexitongApi.Question{
		Short: []xuexitongApi.ShortQue{{OpFromAnswer: map[string][]string{"简答": {""}}}},
	}) {
		t.Fatal("hasUnansweredChapterQuestion(blank short answer) = false, want true")
	}
	if hasUnansweredChapterQuestion(&xuexitongApi.Question{
		Other: []xuexitongApi.OtherQue{{OpFromAnswer: map[string][]string{"回复": {"答案"}}}},
	}) {
		t.Fatal("hasUnansweredChapterQuestion(answered other) = true, want false")
	}
	if !hasUnansweredChapterQuestion(&xuexitongApi.Question{
		Matching: []xuexitongApi.MatchingQue{{}},
	}) {
		t.Fatal("hasUnansweredChapterQuestion(unanswered matching) = false, want true")
	}
}

func TestEnsureQuestionAnswerMapsInitializesNilMaps(t *testing.T) {
	question := &xuexitongApi.Question{
		Short:           []xuexitongApi.ShortQue{{}},
		TermExplanation: []xuexitongApi.TermExplanationQue{{}},
		Essay:           []xuexitongApi.EssayQue{{}},
		Other:           []xuexitongApi.OtherQue{{}},
	}

	ensureQuestionAnswerMaps(question)
	if question.Short[0].OpFromAnswer == nil {
		t.Fatal("Short OpFromAnswer is nil")
	}
	if question.TermExplanation[0].OpFromAnswer == nil {
		t.Fatal("TermExplanation OpFromAnswer is nil")
	}
	if question.Essay[0].OpFromAnswer == nil {
		t.Fatal("Essay OpFromAnswer is nil")
	}
	if question.Other[0].OpFromAnswer == nil {
		t.Fatal("Other OpFromAnswer is nil")
	}
}

type rendezvous struct {
	need    int32
	arrived atomic.Int32
	ready   chan struct{}
}

func newRendezvous(need int32) *rendezvous {
	return &rendezvous{need: need, ready: make(chan struct{})}
}

func (r *rendezvous) wait() {
	if r.arrived.Add(1) == r.need {
		close(r.ready)
	}
	select {
	case <-r.ready:
	case <-time.After(2 * time.Second):
	}
}

func configUserForTest() config.User {
	return config.User{AccountType: "XUEXITONG", Account: "user", Password: "pass", TaskKind: config.TaskKindTaskPoints}
}

func containsLogLine(lines []string, pattern string) bool {
	for _, line := range lines {
		if strings.Contains(line, pattern) {
			return true
		}
	}
	return false
}

func (activity *XXTActivity) executeBatch(ctx context.Context, workers []*workerSession, batch []taskUnit, state batchProgressState) courseRunResult {
	executor := newTaskExecutorWithWorkers(activity, workers)
	defer executor.close()
	return activity.executeBatchWithExecutor(ctx, executor, nil, batch, state)
}
