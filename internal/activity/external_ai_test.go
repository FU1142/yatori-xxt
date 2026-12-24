package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func testAIActivity(url string) *XXTActivity {
	return &XXTActivity{Settings: config.AppConfig{AnswerMode: config.AnswerCustom, AIBaseURL: url, AIProtocol: config.Responses, AIKey: "key", AIModel: "model"}}
}

func TestChapterExternalAIDoesNotFallBack(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"output_text":"[\"甲\"]"}`))
	}))
	defer server.Close()
	old := getXXTAIAnswerResultAction
	t.Cleanup(func() { getXXTAIAnswerResultAction = old })
	builtinCalls := 0
	getXXTAIAnswerResultAction = func(context.Context, *api.Session, string, string, string, question.AIChatMessages) (api.XXTAIAnswerResult, error) {
		builtinCalls++
		return api.XXTAIAnswerResult{Answers: []string{"乙"}}, nil
	}
	question := api.Question{Choice: []api.ChoiceQue{{Type: question.SingleChoice, Qid: "1", Text: "题目", Options: map[string]string{"A": "甲", "B": "乙"}}}}
	if err := testAIActivity(server.URL).answerChapterWork(context.Background(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	if builtinCalls != 0 || question.Choice[0].Answers[0] != "甲" {
		t.Fatalf("external success: builtinCalls=%d answers=%v", builtinCalls, question.Choice[0].Answers)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failing.Close()
	question.Choice[0].Answers = nil
	if err := testAIActivity(failing.URL).answerChapterWork(context.Background(), &api.Session{}, &question); err == nil {
		t.Fatal("expected external AI failure")
	}
	if builtinCalls != 0 || len(question.Choice[0].Answers) != 0 {
		t.Fatalf("fallback: builtinCalls=%d answers=%v", builtinCalls, question.Choice[0].Answers)
	}
	activity := testAIActivity(server.URL)
	activity.Settings.AnswerMode = config.AnswerBuiltin
	if err := activity.answerChapterWork(t.Context(), &api.Session{}, &question); err != nil {
		t.Fatal(err)
	}
	if builtinCalls != 1 || question.Choice[0].Answers[0] != "乙" {
		t.Fatalf("fallback: builtinCalls=%d answers=%v", builtinCalls, question.Choice[0].Answers)
	}
}

func TestChapterExternalAIValidationFailureDoesNotLogResponseBody(t *testing.T) {
	const body = `{"output_text":"not-json token=raw-value"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	activity := testAIActivity(server.URL)
	var logs []string
	activity.SetLogger(func(line string) { logs = append(logs, line) })
	question := api.Question{Choice: []api.ChoiceQue{{Type: question.SingleChoice, Qid: "qid-2", Text: "题目", Options: map[string]string{"A": "甲"}}}}
	if err := activity.answerChapterWork(context.Background(), &api.Session{}, &question); err == nil {
		t.Fatal("expected validation failure")
	}
	text := strings.Join(logs, "\n")
	if strings.Contains(text, "token=raw-value") {
		t.Fatal("raw AI value in logs")
	}
	for _, want := range []string{"qid=qid-2", "外部 AI 回复不是 JSON 字符串数组"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing diagnostic %q: %s", want, text)
		}
	}
}

func TestWorkAndExamExternalAISuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"output_text":"[\"甲\"]"}`))
	}))
	defer server.Close()
	activity := testAIActivity(server.URL)
	course := &aggregation.Course{CourseName: "课程"}
	work := &aggregation.Work{Name: "作业"}
	workQuestion := &aggregation.WorkQuestion{WorkAnswer: api.WorkAnswer{
		QType: question.SingleChoice, Question: question.Question{Type: "单选题", Content: "题目", Options: []string{"甲", "乙"}},
	}}
	if err := activity.writeWorkQuestionForAI(context.Background(), &api.Session{}, course, work, workQuestion, 1); err != nil {
		t.Fatal(err)
	}
	if len(workQuestion.Question.Answers) != 1 || workQuestion.Question.Answers[0] != "甲" {
		t.Fatalf("work answers=%v", workQuestion.Question.Answers)
	}
	exam := &aggregation.Exam{Name: "考试"}
	examQuestion := &aggregation.ExamQuestion{ExamAnswer: api.ExamAnswer{
		QType: question.SingleChoice, Question: question.Question{Type: "单选题", Content: "题目", Options: []string{"甲", "乙"}},
	}}
	if err := activity.writeExamQuestionForAI(context.Background(), &api.Session{}, course, exam, examQuestion, 1); err != nil {
		t.Fatal(err)
	}
	if len(examQuestion.Question.Answers) != 1 || examQuestion.Question.Answers[0] != "甲" {
		t.Fatalf("exam answers=%v", examQuestion.Question.Answers)
	}
}
