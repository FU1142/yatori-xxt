package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestRunReturnsErrorWhenNoCoursesMatch(t *testing.T) {
	act := &XXTActivity{
		Settings: config.DefaultAppConfig(), Batch: config.Batch{AccountID: "account-a", Kind: config.TaskKindTaskPoints, Courses: []string{"missing"}},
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
	user := testBatch()
	user.Courses = []string{"course-1"}
	var sessionCreates int32
	act := &XXTActivity{
		Settings: config.DefaultAppConfig(), Batch: user,
		pullCourses: func(context.Context) ([]aggregation.Course, error) {
			return []aggregation.Course{{
				Key:        "course-1",
				CourseID:   "course-1",
				CourseName: "课程A",
				IsStart:    false,
			}}, nil
		},
		createWorkerSession: func(context.Context, *aggregation.Course) (*workerSession, error) {
			atomic.AddInt32(&sessionCreates, 1)
			return &workerSession{}, nil
		},
	}

	if result := act.Run(context.Background()); result.Err == nil || !strings.Contains(result.Err.Error(), "尚未开课") {
		t.Fatalf("Run() error = %v, want not-started course error", result.Err)
	}
	if got := atomic.LoadInt32(&sessionCreates); got != 0 {
		t.Fatalf("sessionCreates = %d, want 0 for skipped study-only course", got)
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
		act := &XXTActivity{Batch: testBatch()}
		if field == "workAutoSubmit" {
			act.Batch.WorkAutoSubmit = 2
		} else {
			act.Batch.ExamAutoSubmit = 2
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

func TestTaskExecutionSettingsGuardWrites(t *testing.T) {
	act := &XXTActivity{Batch: config.Batch{AccountID: "account-a", Kind: config.TaskKindTaskPoints}}
	if !act.chapterTestEnabled() || act.courseWorkEnabled() {
		t.Fatal("task_points must enable chapter tests and leave standalone course work disabled")
	}
	act.Batch.Kind = config.TaskKindWorks
	if act.chapterTestEnabled() || !act.courseWorkEnabled() {
		t.Fatal("works must enable standalone course work only")
	}
	act.Batch.Kind = config.TaskKindExams
	if act.chapterTestEnabled() || act.courseWorkEnabled() || !act.examEnabled() {
		t.Fatal("exams must enable standalone exams only")
	}
	act.Batch.ExamAutoSubmit = 1
	if got := act.Batch.WorkAutoSubmit; got != 0 {
		t.Fatalf("examAutoSubmit must not enable course work submission: %d", got)
	}
	act.Batch.WorkAutoSubmit = 1
	if got := act.Batch.WorkAutoSubmit; got != 1 {
		t.Fatalf("workAutoSubmit = %d, want 1", got)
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

func TestChapterScanKeepsGoingAfterFailureAndRestrictsTargets(t *testing.T) {
	restoreScanActions(t)
	var visited []int
	chapterFetchCardsAction = func(_ *xuexitongApi.Session, _ *aggregation.ChapterList, nodes []int, index, courseID, classID, cpi int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		visited = append(visited, nodes[index])
		if index == 0 {
			panic("bad chapter")
		}
		return nil, nil, errors.New("章节未开放")
	}
	act := &XXTActivity{Batch: testBatch(), workers: newWorkerPool(1)}
	chapters := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 1, Name: "第一章", PointTotal: 1}, {ID: 2, Name: "第二章", PointTotal: 1}}}
	scan := func() scanResult {
		result, err := act.scanChapters(t.Context(), &workerSession{}, &aggregation.Course{}, chapters, []int{1, 2}, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if r := scan(); len(r.failures) != 2 || len(visited) != 2 || !strings.Contains(r.failures[0], "第一章") || !strings.Contains(r.failures[1], "未开放") {
		t.Fatalf("result=%+v visited=%v", r, visited)
	}
	visited = nil
	act.Batch.Target = &config.TaskTarget{ChapterIDs: []int{2}}
	chapters.Knowledge[0].PointTotal = 0
	if r := scan(); len(r.failures) != 1 || len(visited) != 1 || visited[0] != 2 {
		t.Fatalf("result=%+v visited=%v", r, visited)
	}
}

func TestEmptySelectionCannotRunAllCourses(t *testing.T) {
	act := batchForTest(t, 1, func(*aggregation.Course) (scanResult, error) {
		t.Error("ran an unselected course")
		return scanResult{}, nil
	})
	act.pullCourses = func(context.Context) ([]aggregation.Course, error) {
		t.Error("unexpected remote call")
		return nil, nil
	}
	act.Batch.Courses = nil
	if act.Run(t.Context()).Err == nil {
		t.Fatal("empty selection accepted")
	}
	act.Batch.Courses = []string{"a"}
	act.Batch.Target = &config.TaskTarget{ClassID: "a"}
	if act.Run(t.Context()).Err == nil {
		t.Fatal("empty target accepted")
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

func testBatch() config.Batch {
	return config.Batch{AccountID: "account-a", Kind: config.TaskKindTaskPoints}
}

func containsLogLine(lines []string, pattern string) bool {
	for _, line := range lines {
		if strings.Contains(line, pattern) {
			return true
		}
	}
	return false
}

func batchForTest(t *testing.T, n int, scan func(*aggregation.Course) (scanResult, error)) *XXTActivity {
	t.Helper()
	user := testBatch()
	courses := make([]aggregation.Course, n)
	for i := range courses {
		id := fmt.Sprintf("course-%d", i)
		courses[i] = aggregation.Course{Key: id, CourseName: id, IsStart: true}
		user.Courses = append(user.Courses, id)
	}
	return &XXTActivity{Settings: config.DefaultAppConfig(), Batch: user,
		pullCourses:         func(context.Context) ([]aggregation.Course, error) { return courses, nil },
		createWorkerSession: func(context.Context, *aggregation.Course) (*workerSession, error) { return &workerSession{}, nil },
		scanCourse:          func(_ context.Context, _ *workerSession, c *aggregation.Course) (scanResult, error) { return scan(c) },
	}
}

func TestBoundedCourseConcurrency(t *testing.T) {
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var active, peak atomic.Int32
	act := batchForTest(t, 4, func(*aggregation.Course) (scanResult, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for before := peak.Load(); before < n && !peak.CompareAndSwap(before, n); before = peak.Load() {
		}
		entered <- struct{}{}
		<-release
		return scanResult{}, nil
	})
	act.Settings.WorkerCount = 2
	done := make(chan RunSummary, 1)
	go func() { done <- act.Run(context.Background()) }()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("课程没有并发执行")
		}
	}
	close(release)
	result := <-done
	if peak.Load() != 2 || result.CompletedCourses != 4 || result.Err != nil {
		t.Fatalf("peak=%d result=%+v", peak.Load(), result)
	}
}

func TestBatchRetainsOnlyRequestedUnitsAndNeverReplaysUnknownWrites(t *testing.T) {
	var calls []string
	act := batchForTest(t, 1, func(c *aggregation.Course) (scanResult, error) {
		var scan scanResult
		for _, id := range []string{"skip", "unknown", "unknown", "panic", "ok"} {
			scan.units = append(scan.units, taskUnit{Meta: taskMeta{ItemID: id, Title: id}, Run: func(context.Context, *workerSession) error {
				calls = append(calls, id)
				switch id {
				case "unknown":
					return xuexitongApi.ErrRemoteWriteOutcomeUnknown
				case "panic":
					panic("测试异常")
				}
				return nil
			}})
		}
		return scan, nil
	})
	act.Batch.Target = &config.TaskTarget{ClassID: "course-0", ItemIDs: []string{"unknown", "panic", "ok", "missing"}, ChapterIDs: []int{101}}
	act.Settings.WorkerCount = 1
	var progress []ProgressUpdate
	act.SetProgressReporter(func(update ProgressUpdate) { progress = append(progress, update) })
	result := act.Run(context.Background())
	if strings.Join(calls, ",") != "unknown,panic,ok" || result.FailedCourses != 1 || result.CompletedUnits != 1 || result.FailedUnits != 3 || len(result.Failures) != 3 || result.Err == nil {
		t.Fatalf("calls=%v result=%+v", calls, result)
	}
	last := progress[len(progress)-1]
	if !last.CourseFinished || last.TotalUnits != 4 || last.CompletedUnits != 1 || last.FailedUnits != 3 || last.Message != "失败" {
		t.Fatalf("last=%+v", last)
	}
	for _, u := range progress {
		if u.Message != "已就绪" && u.Message != "失败" && u.Message != "已完成" && u.Message != "进行中" {
			t.Fatalf("unexpected status=%+v", u)
		}
	}
}

func TestCourseFailuresDoNotStopOtherCoursesOrTriggerRescan(t *testing.T) {
	var scans atomic.Int32
	act := batchForTest(t, 3, func(c *aggregation.Course) (scanResult, error) {
		scans.Add(1)
		switch c.Key {
		case "course-0":
			return scanResult{}, errors.New("扫描失败")
		case "course-1":
			panic("课程数据异常")
		}
		return scanResult{units: []taskUnit{{Meta: taskMeta{ItemID: "ok"}, Run: func(context.Context, *workerSession) error { return nil }}}}, nil
	})
	result := act.Run(context.Background())
	if scans.Load() != 3 || result.FailedCourses != 2 || result.CompletedCourses != 1 || result.CompletedUnits != 1 || len(result.Failures) != 2 {
		t.Fatalf("scans=%d result=%+v", scans.Load(), result)
	}
}

func TestBatchCancellationPreventsNextCourse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls int
	act := batchForTest(t, 3, func(c *aggregation.Course) (scanResult, error) {
		calls++
		cancel()
		return scanResult{}, ctx.Err()
	})
	act.Settings.WorkerCount = 1
	if result := act.Run(ctx); calls != 1 || !errors.Is(result.Err, context.Canceled) {
		t.Fatalf("calls=%d result=%+v", calls, result)
	}
}

func TestSharedTaskWorkers(t *testing.T) {
	const unitsPerCourse = 96
	for _, tc := range []struct{ courses, workers int }{{1, 32}, {1, 12}, {3, 8}, {4, 1}} {
		t.Run(fmt.Sprintf("%d-courses-%d-workers", tc.courses, tc.workers), func(t *testing.T) {
			gate := make(chan struct{})
			entered := make(chan *xuexitongApi.Session, tc.courses*unitsPerCourse)
			var active, peak atomic.Int32
			visits := make([]atomic.Int32, tc.courses*unitsPerCourse)
			var courseIndex atomic.Int32
			act := batchForTest(t, tc.courses, func(c *aggregation.Course) (scanResult, error) {
				offset := int(courseIndex.Add(1)-1) * unitsPerCourse
				var scan scanResult
				for i := range unitsPerCourse {
					scan.units = append(scan.units, taskUnit{Meta: taskMeta{ItemID: fmt.Sprint(i)}, Run: func(ctx context.Context, w *workerSession) error {
						visits[offset+i].Add(1)
						n := active.Add(1)
						defer active.Add(-1)
						for old := peak.Load(); old < n && !peak.CompareAndSwap(old, n); old = peak.Load() {
						}
						entered <- w.remoteSession
						<-gate
						return nil
					}})
				}
				return scan, nil
			})
			act.createWorkerSession = func(context.Context, *aggregation.Course) (*workerSession, error) {
				return &workerSession{remoteSession: &xuexitongApi.Session{UserID: "one"}}, nil
			}
			act.Settings.WorkerCount = tc.workers
			result := make(chan RunSummary, 1)
			go func() { result <- act.Run(t.Context()) }()
			seen := map[*xuexitongApi.Session]bool{}
			timeout := time.After(3 * time.Second)
			for range tc.workers {
				select {
				case session := <-entered:
					if session == nil || session.UserID != "one" || seen[session] {
						t.Error("worker session was not isolated")
					}
					seen[session] = true
				case <-timeout:
					close(gate)
					t.Fatalf("only %d workers entered", len(seen))
				}
			}
			close(gate)
			r := <-result
			for i := range visits {
				if n := visits[i].Load(); n != 1 {
					t.Fatalf("unit %d ran %d times", i, n)
				}
			}
			t.Logf("peak=%d completed=%d", peak.Load(), r.CompletedUnits)
			if int(peak.Load()) != tc.workers || r.CompletedUnits != tc.courses*unitsPerCourse || r.CompletedCourses != tc.courses || r.Err != nil {
				t.Fatal(r)
			}
		})
	}
}

func TestParallelChapterScan(t *testing.T) {
	restoreScanActions(t)
	gate := make(chan struct{})
	entered := make(chan int, 2)
	chapterFetchCardsAction = func(_ *xuexitongApi.Session, _ *aggregation.ChapterList, _ []int, index, courseID, classID, cpi int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		entered <- index
		<-gate
		return nil, nil, fmt.Errorf("node-%d", index)
	}
	act := &XXTActivity{workers: newWorkerPool(2), Batch: testBatch()}
	chapters := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{PointTotal: 1}, {PointTotal: 1}}}
	done := make(chan scanResult, 1)
	go func() {
		r, err := act.scanChapters(t.Context(), &workerSession{}, &aggregation.Course{}, chapters, []int{1, 2}, 1, 1)
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(gate)
			<-done
			t.Fatal("chapters serialized")
		}
	}
	close(gate)
	r := <-done
	if len(r.failures) != 2 || !strings.Contains(r.failures[0], "node-0") || !strings.Contains(r.failures[1], "node-1") {
		t.Fatal(r)
	}
}

func TestEncRecoveryBoundaries(t *testing.T) {
	old := loginForEncRecovery
	t.Cleanup(func() { loginForEncRecovery = old })
	for _, tc := range []struct {
		name                    string
		reject                  error
		successAfter, wantLogin int
	}{
		{"recover", xuexitongApi.ErrEncRejected, 1, 1},
		{"bounded", xuexitongApi.ErrEncRejected, 3, 2},
		{"unknown", errors.Join(xuexitongApi.ErrEncRejected, xuexitongApi.ErrRemoteWriteOutcomeUnknown), 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := &workerSession{remoteSession: &xuexitongApi.Session{Password: "test", UserID: "one"}}
			logins, writes, retries := 0, 0, 0
			loginForEncRecovery = func(ctx context.Context, fresh *xuexitongApi.Session) error {
				if fresh == worker.remoteSession || fresh.UserID != "one" {
					t.Fatal("wrong session")
				}
				logins++
				return nil
			}
			_, err := retryEncWrite(t.Context(), &retries, func() (string, error) {
				writes++
				if writes <= tc.successAfter {
					return "", tc.reject
				}
				return "ok", nil
			}, func() error { return reloginAfterEncError(t.Context(), worker) })
			if logins != tc.wantLogin || writes != tc.wantLogin+1 || (err == nil) != (tc.successAfter == tc.wantLogin) {
				t.Fatalf("writes=%d logins=%d err=%v", writes, logins, err)
			}
		})
	}
}
