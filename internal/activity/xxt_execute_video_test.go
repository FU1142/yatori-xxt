package activity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type videoSubmitCall struct {
	playingTime int
	mode        int
	submitType  int
}

func TestExecuteVideoStopsOnPassedBeforeFullDuration(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	oldCard := pageMobileChapterCardAction
	t.Cleanup(func() { pageMobileChapterCardAction = oldCard })
	pageMobileChapterCardAction = func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (any, string, error) {
		t.Fatal("successful submit must not query a potentially stale card")
		return nil, "", nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool {
		t.Fatal("successful submit must not keep playing or wait for confirmation")
		return false
	}
	calls := 0
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		return `{"isPassed":true}`, nil
	}
	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 120, PlayTime: 60, JobID: "job-1", Type: xuexitongApi.Video})
	if err != nil || calls != 1 {
		t.Fatalf("error = %v, submits = %d, want one successful submit", err, calls)
	}
}

func TestExecuteVideoSubmitsStartThenFinish(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool {
		return true
	}
	var calls []videoSubmitCall
	submitStudyTimeFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, playingTime int, mode int, submitType int) (string, error) {
		calls = append(calls, videoSubmitCall{playingTime: playingTime, mode: mode, submitType: submitType})
		if len(calls) == 1 {
			return `{"isPassed":false}`, nil
		}
		return `{"isPassed":true}`, nil
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{
		Duration: 10,
		PlayTime: 0,
		JobID:    "job-1",
		Type:     xuexitongApi.Video,
	})
	if err != nil {
		t.Fatalf("executeMedia() error = %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %+v, want 2 submit calls", calls)
	}
	if calls[0] != (videoSubmitCall{playingTime: 0, mode: 1, submitType: 3}) {
		t.Fatalf("first call = %+v, want start submit", calls[0])
	}
	if calls[1] != (videoSubmitCall{playingTime: 10, mode: 1, submitType: 0}) {
		t.Fatalf("second call = %+v, want finish submit", calls[1])
	}
}

func TestExecuteVideoSwitchesToWebModeAfterMobile403(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool {
		return true
	}
	var calls []videoSubmitCall
	submitStudyTimeFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, playingTime int, mode int, submitType int) (string, error) {
		calls = append(calls, videoSubmitCall{playingTime: playingTime, mode: mode, submitType: submitType})
		if len(calls) == 1 {
			return "", errors.New("failed to fetch video, status code: 403")
		}
		if playingTime >= dto.Duration {
			return `{"isPassed":true}`, nil
		}
		return `{"isPassed":false}`, nil
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{
		Duration: 10,
		PlayTime: 0,
		JobID:    "job-1",
		Type:     xuexitongApi.Video,
	})
	if err != nil {
		t.Fatalf("executeMedia() error = %v", err)
	}
	if len(calls) < 2 {
		t.Fatalf("calls = %+v, want web retry", calls)
	}
	if calls[0].mode != 1 || calls[1].mode != 0 {
		t.Fatalf("modes = %+v, want mobile then web", calls)
	}
}

func TestExecuteVideoContinuesRiskControl500UntilUnfinished(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, playingTime int, mode int, submitType int) (string, error) {
		calls++
		return "", errors.New("failed to fetch video, status code: 500")
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{
		Duration: 10,
		PlayTime: 0,
		JobID:    "job-1",
		Type:     xuexitongApi.Video,
	})
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("executeMedia() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if calls != 9 || len(delays) != 8 || delays[0] != time.Second {
		t.Fatalf("calls = %d, delays = %v, want 9 calls and 1s retry delays before final attempt", calls, delays)
	}
}

func TestExecuteVideoRetriesRiskControl500ThenSucceeds(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("failed to fetch video, status code: 500")
		}
		return `{"isPassed":true}`, nil
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, PlayTime: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if err != nil {
		t.Fatalf("executeMedia() error = %v", err)
	}
	if calls != 2 || len(delays) != 1 || delays[0] != time.Second {
		t.Fatalf("calls = %d, delays = %v, want 2 calls with one 1s retry delay", calls, delays)
	}
}

func TestExecuteVideoStopsAfterTenFinishResubmissions(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		return `{"isPassed":false}`, nil
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, PlayTime: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("executeMedia() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if calls != 11 {
		t.Fatalf("calls = %d, want initial plus 10 resubmissions", calls)
	}
	if len(delays) != 10 {
		t.Fatalf("delays = %v, want 10 delays", delays)
	}
	for _, delay := range delays {
		if delay != 5*time.Second {
			t.Fatalf("delays = %v, want only 5s delays", delays)
		}
	}
}

func TestExecuteVideoRetriesOutTimeOnceThenStops(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		return `{"isPassed":false,"OutTimeMsg":"观看时长超过阈值"}`, nil
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("executeMedia() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if calls != 2 || len(delays) != 1 || delays[0] != 15*time.Second {
		t.Fatalf("calls = %d, delays = %v, want 2 calls and one 15s retry delay", calls, delays)
	}
}

func TestExecuteVideoRetriesOutTimeThenSucceeds(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		if calls == 1 {
			return `{"isPassed":false,"OutTimeMsg":"观看时长超过阈值"}`, nil
		}
		return `{"isPassed":true}`, nil
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, PlayTime: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if err != nil {
		t.Fatalf("executeMedia() error = %v", err)
	}
	if calls != 2 || len(delays) != 1 || delays[0] != 15*time.Second {
		t.Fatalf("calls = %d, delays = %v, want 2 calls with only the 15s retry delay", calls, delays)
	}
}

func TestRunVideoTaskRefreshesPointStatusAfterOutTimeFailure(t *testing.T) {
	restoreVideoActions(t)
	oldPageMobileChapterCardAction := pageMobileChapterCardAction
	t.Cleanup(func() { pageMobileChapterCardAction = oldPageMobileChapterCardAction })

	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool { return true }
	var submitCalls int
	submitStudyTimeFn = func(_ context.Context, _ *xuexitongApi.Session, _ *xuexitongApi.VideoPoint, _ int, _ int, _ int) (string, error) {
		submitCalls++
		t.Logf("Submit call #%d", submitCalls)
		if submitCalls <= 2 {
			return `{"isPassed":false,"OutTimeMsg":"观看时长超过阈值"}`, nil
		}
		return `{"isPassed":true}`, nil
	}
	var refreshCalls int
	pageMobileChapterCardAction = func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
		refreshCalls++
		return videoCardForScan("object-1", "job-1", true), "fresh-enc", nil
	}

	dto := xuexitongApi.VideoPoint{
		CardIndex:   0,
		KnowledgeID: 101,
		ObjectID:    "object-1",
		JobID:       "job-1",
		Duration:    10,
		Type:        xuexitongApi.Video,
		IsSet:       true,
	}
	err := (&XXTActivity{}).runMediaTask(
		context.Background(),
		&workerSession{remoteSession: &xuexitongApi.Session{}},
		taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"},
		videoCourseForTest(),
		videoKnowledgeForTest(),
		dto,
		139484918,
		taskPrefetch{Card: videoCardForScan("object-1", "job-1", true), Enc: "old-enc"},
	)
	if err != nil {
		t.Fatalf("runMediaTask() error = %v", err)
	}
	if refreshCalls != 1 || submitCalls != 3 {
		t.Fatalf("refresh calls = %d, submit calls = %d, want 1 refresh and 3 submits (2 OutTime + 1 successful)", refreshCalls, submitCalls)
	}
}

func TestExecuteVideoStopsAfterThree404Responses(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		return "", errors.New("failed to fetch video, status code: 404")
	}
	var delays []time.Duration
	sleepContextForVideo = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if taskStateForError(err) != taskUnitTerminalFailed {
		t.Fatalf("executeMedia() error = %v, state = %v, want terminal", err, taskStateForError(err))
	}
	if calls != 3 || len(delays) != 2 {
		t.Fatalf("calls = %d, delays = %v, want 3 calls and 2 delays", calls, delays)
	}
}

func TestExecuteVideoAttemptsWebFaceOnlyOnce(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var submitCalls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		submitCalls++
		return "", errors.New("failed to fetch video, status code: 403")
	}
	var facePasses int
	passFacePCAction = func(context.Context, *xuexitongApi.Session, string, string, string, string, string, string, string, string, string) (string, string, string, string, error) {
		facePasses++
		return "", "", "", "", nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool { return true }

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if taskStateForError(err) != taskUnitTerminalFailed {
		t.Fatalf("executeMedia() error = %v, state = %v, want terminal", err, taskStateForError(err))
	}
	if submitCalls != 3 || facePasses != 1 {
		t.Fatalf("submitCalls = %d, facePasses = %d, want 3/1", submitCalls, facePasses)
	}
}

func TestExecuteVideoRejectsMissingPassedField(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	submitStudyTimeFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, playingTime int, mode int, submitType int) (string, error) {
		return `{"status":true}`, nil
	}

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{
		Duration: 10,
		PlayTime: 0,
		JobID:    "job-1",
		Type:     xuexitongApi.Video,
	})
	if err == nil || !strings.Contains(err.Error(), "缺少 isPassed") {
		t.Fatalf("executeMedia() error = %v, want missing isPassed", err)
	}
}

func TestExecuteVideoContinuesUnknownSubmitErrorUntilUnfinished(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	var calls int
	submitStudyTimeFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint, int, int, int) (string, error) {
		calls++
		return "", errors.New("submit failed")
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool { return true }

	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("executeMedia() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if calls != 9 {
		t.Fatalf("calls = %d, want 9", calls)
	}
}

func TestExecuteVideoReturnsContextErrorWhenPlaybackDelayIsCanceled(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	submitStudyTimeFn = func(_ context.Context, remoteSession *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, playingTime int, mode int, submitType int) (string, error) {
		return `{"isPassed":false}`, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	sleepContextForVideo = func(context.Context, time.Duration) bool {
		cancel()
		return false
	}

	err := (&XXTActivity{}).executeMedia(ctx, &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", Kind: "视频", Title: "视频一"}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{
		Duration: 120,
		PlayTime: 0,
		JobID:    "job-1",
		Type:     xuexitongApi.Video,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("executeMedia() error = %v, want context canceled", err)
	}
}

func restoreVideoActions(t *testing.T) {
	t.Helper()
	oldVideoDtoFetchAction := fetchMediaSessionFn
	oldSubmitStudyTime := submitStudyTimeFn
	oldSleepContextForVideo := sleepContextForVideo
	oldPassFacePCAction := passFacePCAction
	t.Cleanup(func() {
		fetchMediaSessionFn = oldVideoDtoFetchAction
		submitStudyTimeFn = oldSubmitStudyTime
		sleepContextForVideo = oldSleepContextForVideo
		passFacePCAction = oldPassFacePCAction
	})
}

func videoCourseForTest() aggregation.Course {
	return aggregation.Course{Key: "139484918", CourseID: "260611988", CourseName: "课程A", Cpi: 484487355}
}

func videoKnowledgeForTest() aggregation.KnowledgeItem {
	return aggregation.KnowledgeItem{ID: 1114652559, Label: "1.1", Name: "绪论"}
}

func TestExecuteVideoForwardsArchiveFaceConfirmation(t *testing.T) {
	restoreVideoActions(t)
	fetchMediaSessionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.VideoPoint) (bool, error) {
		return true, nil
	}
	passFacePCAction = func(context.Context, *xuexitongApi.Session, string, string, string, string, string, string, string, string, string) (string, string, string, string, error) {
		return "uuid", "qr-enc", "archive-object", "confirmed-face-enc", nil
	}
	calls := 0
	submitStudyTimeFn = func(_ context.Context, _ *xuexitongApi.Session, dto *xuexitongApi.VideoPoint, _, _, _ int) (string, error) {
		calls++
		if calls <= 2 {
			return "", errors.New("failed to fetch video, status code: 403")
		}
		if dto.VideoFaceCaptureEnc != "confirmed-face-enc" {
			t.Fatalf("face enc=%s", dto.VideoFaceCaptureEnc)
		}
		return `{"isPassed":true}`, nil
	}
	sleepContextForVideo = func(context.Context, time.Duration) bool { return true }
	err := (&XXTActivity{}).executeMedia(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, videoCourseForTest(), videoKnowledgeForTest(), &xuexitongApi.VideoPoint{Duration: 10, JobID: "job-1", Type: xuexitongApi.Video})
	if err != nil || calls != 3 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
