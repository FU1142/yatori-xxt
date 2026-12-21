package questionbank

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestEncodeFormUsesScriptCompatibleJSONOptions(t *testing.T) {
	form, err := encodeForm(Question{Type: question.ShortAnswer, Content: "题目"})
	if err != nil {
		t.Fatal(err)
	}
	if got := form.Get("type"); got != question.ShortAnswer.String() {
		t.Fatalf("type = %q", got)
	}
	if got := form.Get("options"); got != `["1"]` {
		t.Fatalf("options = %q", got)
	}
	if form.Has("key") {
		t.Fatal("unexpected key")
	}

	form, err = encodeForm(Question{Type: question.Essay, Content: "题目"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := form["options"]; ok {
		t.Fatalf("empty options should be omitted: %#v", form)
	}
	form, err = encodeForm(Question{Type: question.TrueOrFalse, Content: "题目", Options: []Option{{Text: "正确"}, {Text: "错误"}}})
	if err != nil || form.Get("options") != `["对","错"]` {
		t.Fatalf("judgment options = %q, err=%v", form.Get("options"), err)
	}
}

func TestSearchSendsFormWithoutCaching(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("request = %s %s content-type=%q", r.Method, r.URL, r.Header.Get("Content-Type"))
			return
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		if r.Form.Has("key") || r.URL.Query().Get("id") != "test" {
			t.Errorf("unexpected form or url: %v %s", r.Form, r.URL)
		}
		if got := r.Form.Get("question"); got != "a+b & c" {
			t.Errorf("question = %q", got)
		}
		var options []string
		if err := json.Unmarshal([]byte(r.Form.Get("options")), &options); err != nil {
			t.Errorf("options JSON: %v", err)
		}
		if !reflect.DeepEqual(options, []string{"甲", "乙"}) {
			t.Errorf("options = %#v", options)
		}
		calls.Add(1)
		_, _ = w.Write([]byte(`{"code":1,"data":"甲#乙","type":"多选题"}`))
	}))
	defer server.Close()

	q := Question{Type: question.MultipleChoice, Content: "a+b & c", Options: []Option{{Text: "甲"}, {Text: "乙"}}}
	for range 2 {
		result, err := Search(t.Context(), server.URL+"?id=test", q)
		if err != nil {
			t.Fatal(err)
		}
		answers, err := DecodeAnswers(q, result)
		if err != nil || !reflect.DeepEqual(answers, []string{"甲", "乙"}) {
			t.Fatalf("answers=%#v err=%v", answers, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestSearchBusinessFailureIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"code":-1,"msg":"无答案"}`))
	}))
	defer server.Close()

	_, err := Search(t.Context(), server.URL, Question{Type: question.Essay, Content: "题目"})
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestSearchAcceptsNumericMessageOnSuccessfulResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":1,"data":"答案","msg":2}`))
	}))
	defer server.Close()

	result, err := Search(t.Context(), server.URL, Question{Type: question.Essay, Content: "题目"})
	if err != nil {
		t.Fatalf("search() error = %v", err)
	}
	if string(result.Data) != `"答案"` {
		t.Fatalf("result = %#v", result)
	}
}

func TestSearchRejectsRedirects(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalls.Add(1)
		_, _ = w.Write([]byte(`{"code":1,"data":"答案"}`))
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer redirect.Close()

	_, err := Search(t.Context(), redirect.URL, Question{Type: question.Essay, Content: "题目"})
	if err == nil || targetCalls.Load() != 0 {
		t.Fatalf("err=%v targetCalls=%d", err, targetCalls.Load())
	}
}

func TestCanceledSearch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Search(ctx, "http://localhost:12345", Question{Type: question.Essay, Content: "题目"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestDecodeAnswersLiveShapes(t *testing.T) {
	tests := []struct {
		name     string
		question Question
		data     string
		want     []string
	}{
		{name: "multiple", question: Question{Type: question.MultipleChoice, Options: []Option{{Text: "氢"}, {Text: "氧"}}}, data: `"氢#氧"`, want: []string{"氢", "氧"}},
		{name: "two blanks", question: Question{Type: question.FillInTheBlank, BlankCount: 2}, data: `"H₂O#O₂"`, want: []string{"H₂O", "O₂"}},
		{name: "text", question: Question{Type: question.ShortAnswer}, data: `"完整答案"`, want: []string{"完整答案"}},
		{name: "array", question: Question{Type: question.FillInTheBlank, BlankCount: 2}, data: `["甲","乙"]`, want: []string{"甲", "乙"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeAnswers(tt.question, Result{Data: json.RawMessage(tt.data)})
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got=%#v err=%v want=%#v", got, err, tt.want)
			}
		})
	}
}

func TestDecodeAnswersCleansOptionMarkersAndRepeatedSeparators(t *testing.T) {
	question := Question{Type: question.MultipleChoice, Options: []Option{{Key: "A", Text: "A. 甲"}, {Key: "B", Text: "(B)乙"}}}
	answers, err := DecodeAnswers(question, Result{Data: json.RawMessage(`"甲##(B)乙"`)})
	if err != nil || !reflect.DeepEqual(answers, []string{"A. 甲", "(B)乙"}) {
		t.Fatalf("answers=%#v err=%v", answers, err)
	}
}
