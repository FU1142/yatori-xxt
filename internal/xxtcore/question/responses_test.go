package question

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeResponsesURL(t *testing.T) {
	tests := map[string]string{
		"https://example.com":                  "https://example.com/v1/responses",
		"https://example.com/openai":           "https://example.com/openai/responses",
		"https://example.com/openai/":          "https://example.com/openai/responses",
		"https://example.com/openai/responses": "https://example.com/openai/responses",
		"https://example.com/responses":        "https://example.com/responses",
		"https://example.com/v1/":              "https://example.com/v1/responses",
		"https://example.com/v1/responses?x=1": "https://example.com/v1/responses",
		"https://example.com/api/v1/responses": "https://example.com/api/v1/responses",
		"https://example.com/api":              "https://example.com/api/v1/responses",
	}
	for input, want := range tests {
		got, err := NormalizeResponsesURL(input)
		if err != nil || got != want {
			t.Errorf("NormalizeResponsesURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestChatWithResponsesUsesRequestAndNestedContent(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s, content-type = %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"output":[{"content":[{"text":"第一段"},{"text":"第二段"}]}]}`))
	}))
	defer server.Close()

	got, err := chatWithAutoProtocol(context.Background(), ResponsesProvider{BaseURL: server.URL, APIKey: "secret", Model: "model", TimeoutSeconds: 2}, AIChatMessages{Messages: []Message{{Role: "user", Content: "题目"}}}, nil)
	if err != nil {
		t.Fatalf("chatWithAutoProtocol() error = %v", err)
	}
	if got != "第一段\n第二段" || gotAuth != "Bearer secret" {
		t.Fatalf("response = %q auth = %q", got, gotAuth)
	}
	wantBody := map[string]any{
		"model": "model",
		"input": []any{map[string]any{"role": "user", "content": "题目"}},
	}
	if !reflect.DeepEqual(gotBody, wantBody) {
		t.Fatalf("request body = %#v", gotBody)
	}
}

func TestChatWithResponsesSupportsChatCompletions(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"chat result"}}]}`))
	}))
	defer server.Close()

	messages := AIChatMessages{Messages: []Message{{Role: "user", Content: "题目"}}}
	got, err := chatWithAutoProtocol(context.Background(), ResponsesProvider{BaseURL: server.URL + "/v1/chat/completions", APIKey: "key", Model: "model"}, messages, nil)
	if err != nil || got != "chat result" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	wantBody := map[string]any{
		"model":    "model",
		"messages": []any{map[string]any{"role": "user", "content": "题目"}},
	}
	if !reflect.DeepEqual(gotBody, wantBody) {
		t.Fatalf("request body = %#v", gotBody)
	}
}

func TestChatCompletionsParsesTextContentParts(t *testing.T) {
	got, err := parseAIContent([]byte(`{"choices":[{"message":{"content":[{"type":"text","text":"part one"},{"type":"text","text":"part two"}]}}]}`), "chat_completions")
	if err != nil || got != "part one\npart two" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestChatWithResponsesRetriesAndValidates(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"output_text":"ok"}`))
	}))
	defer server.Close()
	var validated string
	var traces []ResponsesAttempt
	got, err := ChatWithResponsesPoolObserved(context.Background(), []ResponsesProvider{{BaseURL: server.URL + "/v1/responses", APIKey: "key", Model: "m", RetryCount: 1}}, AIChatMessages{}, func(value string) error {
		validated = value
		return nil
	}, func(attempt ResponsesAttempt) {
		traces = append(traces, attempt)
	})
	if err != nil || got != "ok" || validated != "ok" || calls.Load() != 2 {
		t.Fatalf("got=%q err=%v validated=%q calls=%d", got, err, validated, calls.Load())
	}
	if len(traces) != 2 || traces[0].Number != 1 || traces[0].Error == "" || traces[1].Number != 2 || traces[1].ResponseBody != `{"output_text":"ok"}` || traces[1].Error != "" {
		t.Fatalf("retry traces=%#v", traces)
	}
}

func TestChatWithResponsesPoolObservedPreservesAttemptBodies(t *testing.T) {
	var traces []ResponsesAttempt
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"完整错误响应"}`))
	}))
	defer server.Close()
	_, err := ChatWithResponsesPoolObserved(context.Background(), []ResponsesProvider{{Name: "provider-a", BaseURL: server.URL, APIKey: "key", Model: "model"}}, AIChatMessages{}, nil, func(attempt ResponsesAttempt) {
		traces = append(traces, attempt)
	})
	if err == nil || len(traces) != 1 || traces[0].Endpoint != server.URL+"/v1/responses" || traces[0].StatusCode != http.StatusBadGateway || traces[0].ResponseBody != `{"error":"完整错误响应"}` || traces[0].Error == "" {
		t.Fatalf("err=%v traces=%#v", err, traces)
	}
}

func TestResponsesObservedPreservesLargeAndPartialResponseBodies(t *testing.T) {
	large := strings.Repeat("完整正文", 400000)
	for _, tc := range []struct {
		name    string
		body    string
		partial bool
	}{
		{name: "large", body: large},
		{name: "partial", body: "已读取的完整部分", partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.partial {
					w.Header().Set("Content-Length", "1000")
				}
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			var traces []ResponsesAttempt
			_, err := ChatWithResponsesPoolObserved(context.Background(), []ResponsesProvider{{BaseURL: server.URL, APIKey: "key", Model: "m"}}, AIChatMessages{}, nil, func(attempt ResponsesAttempt) {
				traces = append(traces, attempt)
			})
			if err == nil || len(traces) != 1 || traces[0].ResponseBody != tc.body || traces[0].Error == "" {
				t.Fatalf("err=%v traceCount=%d body retained=%t", err, len(traces), len(traces) == 1 && traces[0].ResponseBody == tc.body)
			}
			if traces[0].ParseLimitExceeded != (len(tc.body) > 4<<20) {
				t.Fatalf("parser limit marker = %t, body bytes=%d", traces[0].ParseLimitExceeded, len(tc.body))
			}
		})
	}
}

func TestChatWithResponsesPoolFailsOverInOrder(t *testing.T) {
	previousCursor := responsesCursor.Swap(0)
	t.Cleanup(func() { responsesCursor.Store(previousCursor) })
	var first, second atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	working := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		second.Add(1)
		_, _ = w.Write([]byte(`{"output_text":"success"}`))
	}))
	defer working.Close()
	providers := []ResponsesProvider{
		{Name: "bad", BaseURL: failing.URL, APIKey: "a", Model: "a"},
		{Name: "good", BaseURL: working.URL, APIKey: "b", Model: "b"},
	}
	var traces []ResponsesAttempt
	got, err := ChatWithResponsesPoolObserved(context.Background(), providers, AIChatMessages{}, nil, func(attempt ResponsesAttempt) {
		traces = append(traces, attempt)
	})
	if err != nil || got != "success" || first.Load() != 1 || second.Load() != 1 {
		t.Fatalf("got=%q err=%v first=%d second=%d", got, err, first.Load(), second.Load())
	}
	if len(traces) != 2 || traces[0].Provider != "bad" || traces[0].Error == "" || traces[1].Provider != "good" || traces[1].Error != "" {
		t.Fatalf("provider failover traces=%#v", traces)
	}
}

func TestChatWithResponsesHonorsTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
		_, _ = w.Write([]byte(`{"output_text":"late answer"}`))
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := chatWithAutoProtocol(ctx, ResponsesProvider{BaseURL: server.URL, APIKey: "key", Model: "m", TimeoutSeconds: 1}, AIChatMessages{}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("chatWithAutoProtocol() error = %v, want context deadline exceeded", err)
	}
}
