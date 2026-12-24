package activity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/questionbank"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func testQuestionBankActivity(search questionBankSearch, aiURL string) *XXTActivity {
	activity := testAIActivity(aiURL)
	activity.Settings.AnswerMode = config.AnswerBank
	activity.Settings.QuestionBankURL = "http://localhost:9000/search"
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
	activity := testQuestionBankActivity(func(_ context.Context, _ string, question questionbank.Question) (questionbank.Result, error) {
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

func TestQuestionBankValidationFailureDoesNotFallBackToExternalAI(t *testing.T) {
	var bankCalls atomic.Int32
	var aiCalls atomic.Int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aiCalls.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"[\"乙\"]"}`))
	}))
	defer aiServer.Close()
	activity := testQuestionBankActivity(func(context.Context, string, questionbank.Question) (questionbank.Result, error) {
		bankCalls.Add(1)
		return questionbank.Result{Data: json.RawMessage(`"不存在的选项"`)}, nil
	}, aiServer.URL)
	question := api.Question{Choice: []api.ChoiceQue{{Type: qcore.SingleChoice, Qid: "1", Text: "题目", Options: map[string]string{"A": "甲", "B": "乙"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err == nil {
		t.Fatal("expected bank validation failure")
	}
	if bankCalls.Load() != 1 || aiCalls.Load() != 0 || len(question.Choice[0].Answers) != 0 {
		t.Fatalf("bankCalls=%d aiCalls=%d answers=%v", bankCalls.Load(), aiCalls.Load(), question.Choice[0].Answers)
	}
}

func TestWorkAndExamQuestionBankSuccess(t *testing.T) {
	var bankCalls atomic.Int32
	activity := testQuestionBankActivity(func(_ context.Context, _ string, question questionbank.Question) (questionbank.Result, error) {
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

func TestCustomAIIgnoresSavedQuestionBank(t *testing.T) {
	var aiCalls atomic.Int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aiCalls.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"[\"甲\"]"}`))
	}))
	defer aiServer.Close()
	activity := testAIActivity(aiServer.URL)
	activity.Settings.QuestionBankURL = "http://localhost:9000/search"
	activity.searchQuestionBank = func(context.Context, string, questionbank.Question) (questionbank.Result, error) {
		t.Fatal("inactive question bank must not make a search request")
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
