package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/questionbank"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestChapterWorkParsedPaperReachesQuestionBankAndWholePaperSubmission(t *testing.T) {
	restoreChapterWorkActions(t)
	oldSleep := sleepContextForChapterTest
	t.Cleanup(func() { sleepContextForChapterTest = oldSleep })
	sleepContextForChapterTest = func(context.Context, time.Duration) bool { return true }
	fetchChapterWorkQuestionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.WorkPoint) (xuexitongApi.Question, error) {
		return aggregation.ParseChapterWorkQuestion(`<form id="chapter">
<input id="totalQuestionNum" value="18d912d591ab3760c2aeef0b63a7f323">
<div class="Py-mian1" data="4"><input id="answertype4" value="4"><div class="Py-m1-title"><span class="workTextWrap">简答题干</span></div></div>
<div class="Py-mian1" data="6"><input id="answertype6" value="6"><div class="Py-m1-title"><span class="workTextWrap">论述题干</span></div></div>
<div class="Py-mian1" data="8"><input id="answertype8" value="8"><div class="Py-m1-title"><span class="workTextWrap">其它题干</span></div></div>
</form>`)
	}
	answerChapterWorkFn = defaultAnswerChapterWork
	bankCalls, submitCalls := 0, 0
	activity := testQuestionBankActivity(func(_ context.Context, _ config.QuestionBankConfig, q questionbank.Question) (questionbank.Result, error) {
		bankCalls++
		if q.Content == "" {
			t.Fatal("empty question reached the bank")
		}
		return questionbank.Result{Data: json.RawMessage(`"题库答案"`)}, nil
	}, "")
	saveChapterWorkAnswerFn = func(_ context.Context, _ *xuexitongApi.Session, paper xuexitongApi.Question, submit bool) (string, error) {
		submitCalls++
		if !submit || paper.TotalQuestionNum != "18d912d591ab3760c2aeef0b63a7f323" || paper.AnswerWQBID != "4,6,8" || paper.CourseId != "260" || paper.ClassId != "139" {
			t.Fatalf("submit=%t paper=%+v", submit, paper)
		}
		for _, answers := range []map[string][]string{paper.Short[0].OpFromAnswer, paper.Essay[0].OpFromAnswer, paper.Other[0].OpFromAnswer} {
			for _, answer := range answers {
				if len(answer) != 1 || answer[0] != "题库答案" {
					t.Fatalf("answers=%v", answers)
				}
			}
		}
		return `{"status":true}`, nil
	}
	err := activity.runChapterWorkTask(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, chapterWorkCourse(), chapterWorkDTO(), taskPrefetch{Card: workCard(true)})
	if err != nil || bankCalls != 3 || submitCalls != 1 {
		t.Fatalf("err=%v bank=%d submit=%d", err, bankCalls, submitCalls)
	}
}

func TestChapterTestRestsAfterSuccessfulTaskPoint(t *testing.T) {
	restoreChapterWorkActions(t)
	oldSleep := sleepContextForChapterTest
	t.Cleanup(func() { sleepContextForChapterTest = oldSleep })
	var delays []time.Duration
	activity := &XXTActivity{}
	sleepContextForChapterTest = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		release, err := activity.acquireWorkExamSlot(context.Background())
		if err != nil {
			t.Errorf("acquire work/exam slot during rest: %v", err)
			return false
		}
		release()
		return true
	}
	stubChapterWorkQuestionActions()
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		return `{"status":true}`, nil
	}

	if err := activity.runChapterWorkTask(
		context.Background(),
		&workerSession{remoteSession: &xuexitongApi.Session{}},
		taskMeta{},
		chapterWorkCourse(),
		chapterWorkDTO(),
		taskPrefetch{Card: workCard(true)},
	); err != nil {
		t.Fatalf("runChapterWorkTask() error = %v", err)
	}
	if len(delays) != 1 || delays[0] < 10*time.Second || delays[0] > 30*time.Second {
		t.Fatalf("delays=%v, want one post-completion delay between 10s and 30s", delays)
	}
}

func TestChapterTestFailureDoesNotRest(t *testing.T) {
	restoreChapterWorkActions(t)
	oldSleep := sleepContextForChapterTest
	t.Cleanup(func() { sleepContextForChapterTest = oldSleep })
	var delayCalls int
	sleepContextForChapterTest = func(context.Context, time.Duration) bool {
		delayCalls++
		return true
	}
	stubChapterWorkQuestionActions()
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		return `{"status":false,"msg":"未提交"}`, nil
	}

	if err := runChapterWorkForTest(context.Background(), workCard(true)); err == nil {
		t.Fatal("runChapterWorkTask() error = nil, want submission failure")
	}
	if delayCalls != 0 {
		t.Fatalf("delay calls = %d, want none for a failed task point", delayCalls)
	}
}

func TestChapterTestCancellationDuringRestKeepsSuccessfulResult(t *testing.T) {
	restoreChapterWorkActions(t)
	oldSleep := sleepContextForChapterTest
	t.Cleanup(func() { sleepContextForChapterTest = oldSleep })
	ctx, cancel := context.WithCancel(context.Background())
	sleepContextForChapterTest = func(context.Context, time.Duration) bool {
		cancel()
		return false
	}
	stubChapterWorkQuestionActions()
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		return `{"status":true}`, nil
	}

	if err := runChapterWorkForTest(ctx, workCard(true)); err != nil {
		t.Fatalf("runChapterWorkTask() error = %v after successful submission", err)
	}
}

func TestRemoteWriteOutcomeStaysUnfinishedUntilKnownStatus(t *testing.T) {
	err := fmt.Errorf("write response lost: %w", xuexitongApi.ErrRemoteWriteOutcomeUnknown)
	if got := taskStateForError(err); got != taskUnitUnfinished {
		t.Fatalf("taskStateForError() = %v, want unfinished", got)
	}
	for _, status := range []string{"已交", "已完成", "已批阅"} {
		if !remoteTaskWriteStatusConfirmed(status) {
			t.Fatalf("status %q should confirm a remote write", status)
		}
	}
	for _, status := range []string{"未交", "待做", "已截止", ""} {
		if remoteTaskWriteStatusConfirmed(status) {
			t.Fatalf("status %q must remain unconfirmed", status)
		}
	}
}

func TestValidateChapterWorkAnswersNormalizesChoiceAndJudge(t *testing.T) {
	question := xuexitongApi.Question{
		Choice: []xuexitongApi.ChoiceQue{
			{Type: question.SingleChoice, Qid: "single", Options: map[string]string{"A": "甲", "B": "乙"}, Answers: []string{" a "}},
			{Type: question.MultipleChoice, Qid: "multiple", Options: map[string]string{"A": "甲", "B": "乙"}, Answers: []string{"B", "A"}},
		},
		Judge: []xuexitongApi.JudgeQue{{Type: question.TrueOrFalse, Qid: "judge", Answers: []string{" false "}}},
	}

	if err := validateChapterWorkAnswers(&question); err != nil {
		t.Fatalf("validateChapterWorkAnswers() error = %v", err)
	}
	if got := question.Choice[0].Answers; len(got) != 1 || got[0] != "甲" {
		t.Fatalf("single answers = %v, want [甲]", got)
	}
	if got := question.Choice[1].Answers; len(got) != 2 || got[0] != "乙" || got[1] != "甲" {
		t.Fatalf("multiple answers = %v, want [乙 甲]", got)
	}
	if got := question.Judge[0].Answers; len(got) != 1 || got[0] != "错误" {
		t.Fatalf("judge answers = %v, want [错误]", got)
	}
}

func TestValidateChapterWorkAnswersRejectsIncompleteQuestionMetadata(t *testing.T) {
	question := xuexitongApi.Question{Choice: []xuexitongApi.ChoiceQue{
		{Type: question.SingleChoice, Qid: "valid", Options: map[string]string{"A": "甲"}, Answers: []string{"A"}},
		{Type: question.SingleChoice, Answers: []string{"A"}},
	}}

	err := validateChapterWorkAnswers(&question)
	if err == nil || !strings.Contains(err.Error(), "缺少题号") || !strings.Contains(err.Error(), "缺少选项") {
		t.Fatalf("validateChapterWorkAnswers() error = %v, want incomplete metadata", err)
	}
}

func TestRunWorkTaskTrustsSuccessfulSubmissionWithoutRedundantCheck(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	var answerCalls, submitCalls int
	workerContext := context.WithValue(context.Background(), struct{}{}, "worker")
	answerChapterWorkFn = func(context.Context, *XXTActivity, *xuexitongApi.Session, *xuexitongApi.Question) error {
		answerCalls++
		return nil
	}
	saveChapterWorkAnswerFn = func(ctx context.Context, _ *xuexitongApi.Session, _ xuexitongApi.Question, submit bool) (string, error) {
		submitCalls++
		if ctx != workerContext || !submit {
			t.Error("answered work must submit once with the worker context")
		}
		return `{"status":true}`, nil
	}
	verifyCalls := 0
	pageMobileChapterCardAction = func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
		verifyCalls++
		return workCard(true), "", nil
	}

	err := runChapterWorkForTest(workerContext, workCard(true))
	if err != nil {
		t.Fatalf("runChapterWorkTask() error = %v", err)
	}
	if answerCalls != 1 || submitCalls != 1 || verifyCalls != 0 {
		t.Fatalf("answerCalls = %d, submitCalls = %d, verifyCalls = %d, want 1, 1, 0", answerCalls, submitCalls, verifyCalls)
	}
}

func TestTargetedWorkTrustsSuccessfulSubmissionWithoutRechecking(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	submissions, checks := 0, 0
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		submissions++
		return `{"status":true}`, nil
	}
	pageMobileChapterCardAction = func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
		checks++
		return workCard(checks == 1), "", nil
	}
	activity := &XXTActivity{User: config.User{TaskTargets: []config.TaskTarget{{ClassID: "139", ItemIDs: []string{"selected"}}}}}
	err := activity.runChapterWorkTask(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, chapterWorkCourse(), chapterWorkDTO(), taskPrefetch{Card: workCard(true)})
	if err != nil || submissions != 1 || checks != 0 {
		t.Fatalf("error=%v submissions=%d checks=%d, want one submission and no confirmation request", err, submissions, checks)
	}
}

func TestRunWorkTaskSavesIncompleteAnswersOnce(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	answerChapterWorkFn = func(context.Context, *XXTActivity, *xuexitongApi.Session, *xuexitongApi.Question) error {
		return fmt.Errorf("%w: invalid choice", errIncompleteChapterWorkAnswer)
	}
	var submitModes []bool
	saveChapterWorkAnswerFn = func(_ context.Context, _ *xuexitongApi.Session, _ xuexitongApi.Question, submit bool) (string, error) {
		submitModes = append(submitModes, submit)
		return `{"status":true}`, nil
	}

	err := runChapterWorkForTest(context.Background(), workCard(true))
	if taskStateForError(err) != taskUnitUnfinished || !errors.Is(err, errIncompleteChapterWorkAnswer) {
		t.Fatalf("runChapterWorkTask() error = %v, state = %v, want incomplete unfinished", err, taskStateForError(err))
	}
	if len(submitModes) != 1 || submitModes[0] {
		t.Fatalf("submit modes = %v, want one save", submitModes)
	}
}

func TestRunWorkTaskClassifiesLockedChapterAsUnfinished(t *testing.T) {
	restoreChapterWorkActions(t)
	fetchChapterWorkQuestionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.WorkPoint) (xuexitongApi.Question, error) {
		return xuexitongApi.Question{}, aggregation.ChapterNotOpened{}
	}
	var submitCalls int
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		submitCalls++
		return `{"status":true}`, nil
	}

	err := runChapterWorkForTest(context.Background(), workCard(true))
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("runChapterWorkTask() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if submitCalls != 0 {
		t.Fatalf("submitCalls = %d, want 0", submitCalls)
	}
}

func TestRunWorkTaskRejectsEmptySubmissionResponse(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	var submitCalls int
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		submitCalls++
		return "", nil
	}
	pageMobileChapterCardAction = chapterWorkCards(workCard(false))

	err := runChapterWorkForTest(context.Background(), workCard(true))
	if err == nil {
		t.Fatal("runChapterWorkTask() error = nil, want explicit empty submission response error")
	}
	if submitCalls != 1 {
		t.Fatalf("submitCalls = %d, want 1", submitCalls)
	}
}

func TestRunWorkTaskKeepsEmptyQuestionAsUnfinished(t *testing.T) {
	restoreChapterWorkActions(t)
	fetchChapterWorkQuestionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.WorkPoint) (xuexitongApi.Question, error) {
		return xuexitongApi.Question{}, nil
	}
	var submitCalls int
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		submitCalls++
		return `{"status":true}`, nil
	}

	err := runChapterWorkForTest(context.Background(), workCard(true))
	if taskStateForError(err) != taskUnitUnfinished {
		t.Fatalf("runChapterWorkTask() error = %v, state = %v, want unfinished", err, taskStateForError(err))
	}
	if submitCalls != 0 {
		t.Fatalf("submitCalls = %d, want 0", submitCalls)
	}
}

func TestRunWorkTaskDoesNotRetryExplicitFailure(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	var submitCalls int
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		submitCalls++
		return `{"status":false}`, nil
	}

	err := runChapterWorkForTest(context.Background(), workCard(true))
	if taskStateForError(err) != taskUnitTerminalFailed {
		t.Fatalf("runChapterWorkTask() error = %v, state = %v, want terminal", err, taskStateForError(err))
	}
	if submitCalls != 1 {
		t.Fatalf("submitCalls = %d, want 1", submitCalls)
	}
}

func TestFillChapterWorkQuestionContextUsesPointMetadata(t *testing.T) {
	question := xuexitongApi.Question{}
	fillChapterWorkQuestionContext(&question, xuexitongApi.WorkPoint{
		CourseID: "course-1", ClassID: "class-1", Cpi: "cpi-1", KnowledgeID: 42, WorkID: "work-1", JobID: "job-1",
	}, aggregation.Course{Cpi: 99})
	if question.CourseId != "course-1" || question.ClassId != "class-1" || question.Cpi != "cpi-1" || question.Knowledgeid != "42" || question.WorkId != "work-1" || question.JobId != "job-1" {
		t.Fatalf("question context = %+v", question)
	}
}

func TestRunWorkTaskKeepsTransportFailureRetryable(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		return "", errors.New("transport failed")
	}
	err := runChapterWorkForTest(context.Background(), workCard(true))
	if taskStateForError(err) != taskUnitRetryableFailed {
		t.Fatalf("runChapterWorkTask() error = %v, state = %v, want retryable", err, taskStateForError(err))
	}
}

func TestRunWorkTaskLogsFailedSubmissionResponseBody(t *testing.T) {
	restoreChapterWorkActions(t)
	stubChapterWorkQuestionActions()
	const response = `<html><body>upstream rejected</body></html>`
	saveChapterWorkAnswerFn = func(context.Context, *xuexitongApi.Session, xuexitongApi.Question, bool) (string, error) {
		return response, errors.New("submission failed")
	}
	var logs []string
	activity := &XXTActivity{}
	activity.SetLogger(func(message string) { logs = append(logs, message) })
	err := activity.runChapterWorkTask(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, chapterWorkCourse(), chapterWorkDTO(), taskPrefetch{Card: workCard(true)})
	if err == nil || !containsLogLine(logs, "响应体: "+response) {
		t.Fatalf("error=%v logs=%v, want complete response body", err, logs)
	}
}

func restoreChapterWorkActions(t *testing.T) {
	t.Helper()
	oldPage := pageMobileChapterCardAction
	oldParse := fetchChapterWorkQuestionFn
	oldAnswer := answerChapterWorkFn
	oldSubmit := saveChapterWorkAnswerFn
	t.Cleanup(func() {
		pageMobileChapterCardAction = oldPage
		fetchChapterWorkQuestionFn = oldParse
		answerChapterWorkFn = oldAnswer
		saveChapterWorkAnswerFn = oldSubmit
	})
}

func stubChapterWorkQuestionActions() {
	fetchChapterWorkQuestionFn = func(context.Context, *xuexitongApi.Session, *xuexitongApi.WorkPoint) (xuexitongApi.Question, error) {
		return xuexitongApi.Question{Choice: []xuexitongApi.ChoiceQue{{Qid: "q1", Answers: []string{"A"}}}}, nil
	}
	answerChapterWorkFn = func(context.Context, *XXTActivity, *xuexitongApi.Session, *xuexitongApi.Question) error {
		return nil
	}
}

func runChapterWorkForTest(ctx context.Context, initialCard any) error {
	return (&XXTActivity{}).runChapterWorkTask(
		ctx,
		&workerSession{remoteSession: &xuexitongApi.Session{}},
		taskMeta{CourseName: "课程A", KnowledgeLabel: "1.1", KnowledgeName: "绪论", KnowledgeID: 101, Kind: "作业", Title: "章节测试"},
		chapterWorkCourse(),
		chapterWorkDTO(),
		taskPrefetch{Card: initialCard},
	)
}

func chapterWorkCourse() aggregation.Course {
	return aggregation.Course{Key: "139", CourseID: "260", CourseName: "课程A", Cpi: 484}
}

func chapterWorkDTO() xuexitongApi.WorkPoint {
	return xuexitongApi.WorkPoint{CardIndex: 0, CourseID: "260", ClassID: "139", KnowledgeID: 101, WorkID: "work-1"}
}

func workCard(job bool) any {
	return map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"property": map[string]interface{}{"workid": "work-1"},
				"enc":      "enc-1",
				"job":      job,
			},
		},
		"defaults": map[string]interface{}{"ktoken": "token-1", "userid": "user-1"},
	}
}

func chapterWorkCards(cards ...any) func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
	index := 0
	return func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
		if index >= len(cards) {
			return cards[len(cards)-1], "", nil
		}
		card := cards[index]
		index++
		return card, "", nil
	}
}
