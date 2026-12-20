package questionbank

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestEncodeFormUsesScriptCompatibleJSONOptions(t *testing.T) {
	form, err := encodeForm("test-key", Question{Type: question.ShortAnswer, Content: "题目"})
	if err != nil {
		t.Fatal(err)
	}
	if got := form.Get("type"); got != question.ShortAnswer.String() {
		t.Fatalf("type = %q", got)
	}
	if got := form.Get("options"); got != `["1"]` {
		t.Fatalf("options = %q", got)
	}
	if got := form.Get("key"); got != "test-key" {
		t.Fatalf("key = %q", got)
	}

	form, err = encodeForm("test-key", Question{Type: question.Essay, Content: "题目"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := form["options"]; ok {
		t.Fatalf("empty options should be omitted: %#v", form)
	}
	form, err = encodeForm("test-key", Question{Type: question.TrueOrFalse, Content: "题目", Options: []Option{{Text: "正确"}, {Text: "错误"}}})
	if err != nil || form.Get("options") != `["对","错"]` {
		t.Fatalf("judgment options = %q, err=%v", form.Get("options"), err)
	}
}

func TestSearchRetriesTransportFailureAndParsesForm(t *testing.T) {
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
		if got := r.Form.Get("key"); got != "key&value" {
			t.Errorf("key = %q", got)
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
		if calls.Add(1) == 1 {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("test server does not support hijacking")
				return
			}
			connection, _, err := hijacker.Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = connection.Close()
			return
		}
		_, _ = w.Write([]byte(`{"code":1,"data":"甲#乙","type":"多选题"}`))
	}))
	defer server.Close()

	retries := 1
	result, err := search(context.Background(), server.Client(), server.URL, config.QuestionBankConfig{APIKey: "key&value", TimeoutSeconds: 1, RetryCount: &retries}, Question{Type: question.MultipleChoice, Content: "a+b & c", Options: []Option{{Text: "甲"}, {Text: "乙"}}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Attempts != 2 || calls.Load() != 2 || result.StatusCode != http.StatusOK {
		t.Fatalf("result = %#v calls=%d", result, calls.Load())
	}
	if len(result.Trace) != 2 || result.Trace[0].Number != 1 || result.Trace[0].Error == "" || result.Trace[1].Number != 2 || result.Trace[1].Error != "" || result.Trace[1].ResponseBody != result.Raw {
		t.Fatalf("retry trace = %#v", result.Trace)
	}
	answers, err := DecodeAnswers(Question{Type: question.MultipleChoice, Content: "题目", Options: []Option{{Text: "甲"}, {Text: "乙"}}}, result)
	if err != nil || !reflect.DeepEqual(answers, []string{"甲", "乙"}) {
		t.Fatalf("answers = %#v, err=%v", answers, err)
	}
}
func TestSearchBusinessFailureIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"code":-1,"msg":"无答案"}`))
	}))
	defer server.Close()

	retries := 3
	_, err := search(context.Background(), server.Client(), server.URL, config.QuestionBankConfig{APIKey: "test-key", RetryCount: &retries}, Question{Type: question.Essay, Content: "题目"})
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestSearchAcceptsNumericMessageOnSuccessfulResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":1,"data":"答案","msg":2}`))
	}))
	defer server.Close()

	result, err := search(context.Background(), server.Client(), server.URL, config.QuestionBankConfig{APIKey: "test-key"}, Question{Type: question.Essay, Content: "题目"})
	if err != nil {
		t.Fatalf("search() error = %v", err)
	}
	if string(result.Data) != `"答案"` || result.Attempts != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestSearchFallsBackToSecondEndpointAfterBusinessFailure(t *testing.T) {
	var primaryCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		primaryCalls.Add(1)
		_, _ = w.Write([]byte(`{"code":-1,"msg":"无答案"}`))
	}))
	defer primary.Close()
	var backupCalls atomic.Int32
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		backupCalls.Add(1)
		_, _ = w.Write([]byte(`{"code":1,"data":"答案"}`))
	}))
	defer backup.Close()

	result, err := searchEndpoints(context.Background(), primary.Client(), []string{primary.URL, backup.URL}, config.QuestionBankConfig{APIKey: "test-key"}, Question{Type: question.Essay, Content: "题目"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Endpoint != backup.URL || result.Attempts != 2 || primaryCalls.Load() != 1 || backupCalls.Load() != 1 {
		t.Fatalf("result=%#v primary=%d backup=%d", result, primaryCalls.Load(), backupCalls.Load())
	}
	if len(result.Trace) != 2 || result.Trace[0].Endpoint != primary.URL || result.Trace[0].ResponseBody != `{"code":-1,"msg":"无答案"}` || result.Trace[0].Error == "" || result.Trace[1].Endpoint != backup.URL {
		t.Fatalf("trace=%#v", result.Trace)
	}
}

func TestSearchDoesNotSendKeyErrorToFallbackEndpoint(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":400,"msg":"API密钥无效"}`))
	}))
	defer primary.Close()
	var backupCalls atomic.Int32
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		backupCalls.Add(1)
		_, _ = w.Write([]byte(`{"code":1,"data":"答案"}`))
	}))
	defer backup.Close()

	_, err := searchEndpoints(context.Background(), primary.Client(), []string{primary.URL, backup.URL}, config.QuestionBankConfig{APIKey: "test-key"}, Question{Type: question.Essay, Content: "题目"})
	if err == nil || backupCalls.Load() != 0 {
		t.Fatalf("err=%v backupCalls=%d", err, backupCalls.Load())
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

	retries := 0
	_, err := search(context.Background(), newClient(time.Second), redirect.URL, config.QuestionBankConfig{APIKey: "test-key", RetryCount: &retries}, Question{Type: question.Essay, Content: "题目"})
	if err == nil || targetCalls.Load() != 0 {
		t.Fatalf("err=%v targetCalls=%d", err, targetCalls.Load())
	}
}

type questionBankRoundTripFunc func(*http.Request) (*http.Response, error)

func (f questionBankRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSearchRetriesClientTimeout(t *testing.T) {
	var calls atomic.Int32
	client := newClient(5 * time.Millisecond)
	client.Transport = questionBankRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	retries := 1
	result, err := search(ctx, client, "https://question-bank.test/search", config.QuestionBankConfig{APIKey: "test-key", RetryCount: &retries}, Question{Type: question.Essay, Content: "题目"})
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() || ctx.Err() != nil || result.Attempts != 2 || calls.Load() != 2 {
		t.Fatalf("result=%#v calls=%d err=%v context=%v", result, calls.Load(), err, ctx.Err())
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
