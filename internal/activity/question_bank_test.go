package activity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/questionbank"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestQuestionBankLogsPrimaryFailureBeforeBackupSuccess(t *testing.T) {
	const primaryBody = `{"code":-1,"msg":"token=raw-value 无答案"}`
	activity := testQuestionBankActivity(func(context.Context, config.QuestionBankConfig, questionbank.Question) (questionbank.Result, error) {
		return questionbank.Result{Data: json.RawMessage(`"甲"`), Trace: []questionbank.Attempt{
			{Endpoint: "primary", Number: 1, StatusCode: 200, ResponseBody: primaryBody, Error: "无答案"},
			{Endpoint: "backup", Number: 2, StatusCode: 200, ResponseBody: `{"code":1,"data":"甲"}`},
		}}, nil
	}, "")
	var logs []string
	activity.SetLogger(func(line string) { logs = append(logs, line) })
	question := api.Question{Choice: []api.ChoiceQue{{Type: qcore.SingleChoice, Qid: "qid-1", Text: "题目", Options: map[string]string{"A": "甲"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(logs, "\n")
	for _, want := range []string{"context=qid=qid-1", primaryBody, "endpoint=primary attempt=1", "endpoint=backup attempt=2", "error=无答案"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing diagnostic %q: %s", want, text)
		}
	}
	if !strings.Contains(text, "[ERROR] 题库尝试") || !strings.Contains(text, "[INFO] 题库尝试") {
		t.Fatalf("attempt levels do not distinguish failure from success: %s", text)
	}
}

func testQuestionBankActivity(search questionBankSearch, aiURL string) *XXTActivity {
	activity := testAIActivity(aiURL)
	activity.QuestionBank = func() config.QuestionBankConfig {
		retries := 0
		return config.QuestionBankConfig{Endpoints: []string{"https://bank.example/api/search"}, APIKey: "test-key", TimeoutSeconds: 1, RetryCount: &retries}
	}
	activity.searchQuestionBank = search
	return activity
}

func TestChapterQuestionBankHasPriority(t *testing.T) {
	var bankCalls atomic.Int32
	var aiCalls atomic.Int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aiCalls.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"[\"乙\"]"}`))
	}))
	defer aiServer.Close()
	activity := testQuestionBankActivity(func(_ context.Context, _ config.QuestionBankConfig, question questionbank.Question) (questionbank.Result, error) {
		bankCalls.Add(1)
		if question.Type != qcore.SingleChoice || len(question.Options) != 2 {
			t.Errorf("question sent to bank = %#v", question)
		}
		return questionbank.Result{Data: json.RawMessage(`"甲"`)}, nil
	}, aiServer.URL)
	question := api.Question{Choice: []api.ChoiceQue{{Type: qcore.SingleChoice, Qid: "1", Text: "题目", Options: map[string]string{"A": "甲", "B": "乙"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	if bankCalls.Load() != 1 || aiCalls.Load() != 0 || !reflect.DeepEqual(question.Choice[0].Answers, []string{"甲"}) {
		t.Fatalf("bankCalls=%d aiCalls=%d answers=%v", bankCalls.Load(), aiCalls.Load(), question.Choice[0].Answers)
	}
}

func TestQuestionBankValidationFailureFallsBackToExternalAI(t *testing.T) {
	var bankCalls atomic.Int32
	var aiCalls atomic.Int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aiCalls.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"[\"乙\"]"}`))
	}))
	defer aiServer.Close()
	activity := testQuestionBankActivity(func(context.Context, config.QuestionBankConfig, questionbank.Question) (questionbank.Result, error) {
		bankCalls.Add(1)
		return questionbank.Result{Data: json.RawMessage(`"不存在的选项"`)}, nil
	}, aiServer.URL)
	question := api.Question{Choice: []api.ChoiceQue{{Type: qcore.SingleChoice, Qid: "1", Text: "题目", Options: map[string]string{"A": "甲", "B": "乙"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	if bankCalls.Load() != 1 || aiCalls.Load() != 1 || !reflect.DeepEqual(question.Choice[0].Answers, []string{"乙"}) {
		t.Fatalf("bankCalls=%d aiCalls=%d answers=%v", bankCalls.Load(), aiCalls.Load(), question.Choice[0].Answers)
	}
}

func TestWorkAndExamQuestionBankSuccess(t *testing.T) {
	var bankCalls atomic.Int32
	activity := testQuestionBankActivity(func(_ context.Context, _ config.QuestionBankConfig, question questionbank.Question) (questionbank.Result, error) {
		bankCalls.Add(1)
		if question.Type != qcore.SingleChoice || len(question.Options) != 2 || question.Options[0].Key != "A" {
			t.Errorf("question sent to bank = %#v", question)
		}
		return questionbank.Result{Data: json.RawMessage(`"甲"`)}, nil
	}, "")
	course := &aggregation.Course{CourseName: "课程"}
	work := &aggregation.Work{Name: "作业"}
	workQuestion := &aggregation.WorkQuestion{WorkAnswer: api.WorkAnswer{
		QType: qcore.SingleChoice, Question: qcore.Question{Type: "单选题", Content: "题目", Options: []string{"甲", "乙"}},
	}}
	if err := activity.writeWorkQuestionForAI(context.Background(), &api.Session{}, course, work, workQuestion, 1); err != nil {
		t.Fatal(err)
	}
	exam := &aggregation.Exam{Name: "考试"}
	examQuestion := &aggregation.ExamQuestion{ExamAnswer: api.ExamAnswer{
		QType: qcore.SingleChoice, Question: qcore.Question{Type: "单选题", Content: "题目", Options: []string{"A甲", "B乙"}},
	}}
	if err := activity.writeExamQuestionForAI(context.Background(), &api.Session{}, course, exam, examQuestion, 1); err != nil {
		t.Fatal(err)
	}
	if bankCalls.Load() != 2 || len(workQuestion.Question.Answers) != 1 || workQuestion.Question.Answers[0] != "甲" || len(examQuestion.Question.Answers) != 1 || examQuestion.Question.Answers[0] != "甲" {
		t.Fatalf("bankCalls=%d work=%v exam=%v", bankCalls.Load(), workQuestion.Question.Answers, examQuestion.Question.Answers)
	}
}

func TestQuestionBankWithoutKeyPreservesExistingExternalAIPath(t *testing.T) {
	var aiCalls atomic.Int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aiCalls.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"[\"甲\"]"}`))
	}))
	defer aiServer.Close()
	activity := testAIActivity(aiServer.URL)
	activity.QuestionBank = func() config.QuestionBankConfig { return config.QuestionBankConfig{APIKey: " \t "} }
	activity.searchQuestionBank = func(context.Context, config.QuestionBankConfig, questionbank.Question) (questionbank.Result, error) {
		t.Fatal("unconfigured question bank must not make a search request")
		return questionbank.Result{}, nil
	}
	question := api.Question{Choice: []api.ChoiceQue{{Type: qcore.SingleChoice, Qid: "1", Text: "题目", Options: map[string]string{"A": "甲"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	if aiCalls.Load() != 1 || !reflect.DeepEqual(question.Choice[0].Answers, []string{"甲"}) {
		t.Fatalf("aiCalls=%d answers=%v", aiCalls.Load(), question.Choice[0].Answers)
	}
}
