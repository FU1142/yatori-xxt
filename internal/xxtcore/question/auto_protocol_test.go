package question

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestAutoProtocolFallbackAndCache(t *testing.T) {
	var paths []string
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Error("missing authorization")
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		requests = append(requests, request)
		if r.URL.Path == "/v1/responses" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"endpoint not found"}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"answer"}}]}`))
	}))
	defer server.Close()
	provider := ResponsesProvider{BaseURL: server.URL + "/v1", APIKey: "key", Model: "model", RetryCount: 2}
	messages := AIChatMessages{Messages: []Message{{Role: "user", Content: "question"}}}
	var traces []ResponsesAttempt
	for i := 0; i < 2; i++ {
		content, err := chatWithAutoProtocolObserved(context.Background(), provider, messages, nil, func(attempt ResponsesAttempt) {
			traces = append(traces, attempt)
		})
		if err != nil || content != "answer" {
			t.Fatalf("content=%q err=%v", content, err)
		}
	}
	if !reflect.DeepEqual(paths, []string{"/v1/responses", "/v1/chat/completions", "/v1/chat/completions"}) {
		t.Fatalf("paths=%v", paths)
	}
	if len(traces) != 3 || traces[0].Protocol != "responses" || traces[0].Error == "" || traces[0].ResponseBody != `{"error":"endpoint not found"}` || traces[1].Protocol != "chat_completions" || traces[1].Error != "" {
		t.Fatalf("protocol switch traces=%#v", traces)
	}
	if requests[0]["input"] == nil || requests[0]["messages"] != nil || requests[1]["messages"] == nil || requests[1]["input"] != nil {
		t.Fatalf("wrong protocol payloads: %v", requests)
	}
	provider.Model = "another-model"
	if _, err := chatWithAutoProtocol(context.Background(), provider, messages, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(paths[3:], []string{"/v1/responses", "/v1/chat/completions"}) {
		t.Fatalf("model change did not invalidate cache: %v", paths)
	}
}

func TestAutoProtocolUsesExplicitURLAndSwitchesBothDirections(t *testing.T) {
	for _, tc := range []struct {
		name, path, first, second, response string
	}{
		{"responses", "/api/v1/responses", "/api/v1/responses", "/api/v1/chat/completions", `{"choices":[{"message":{"content":"ok"}}]}`},
		{"chat", "/api/v1/chat/completions", "/api/v1/chat/completions", "/api/v1/responses", `{"output_text":"ok"}`},
		{"openai", "/openai", "/openai/responses", "/openai/v1/chat/completions", `{"choices":[{"message":{"content":"ok"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if r.URL.Path == tc.first {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				_, _ = w.Write([]byte(tc.response))
			}))
			defer server.Close()
			got, err := chatWithAutoProtocol(context.Background(), ResponsesProvider{BaseURL: server.URL + tc.path, APIKey: "key", Model: "m"}, AIChatMessages{}, nil)
			if got != "ok" || err != nil || !reflect.DeepEqual(paths, []string{tc.first, tc.second}) {
				t.Fatalf("got=%q err=%v paths=%v", got, err, paths)
			}
		})
	}
}

func TestAutoProtocolDoesNotSwitchOnOtherFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		validate func(string) error
	}{
		{"unauthorized", 401, `{"error":"invalid key"}`, nil},
		{"forbidden", 403, `{"error":"responses unsupported"}`, nil},
		{"rate-limit", 429, `{"error":"rate limit"}`, nil},
		{"server-error", 503, `{"error":"unavailable"}`, nil},
		{"missing-model", 404, `{"error":{"code":"model_not_found"}}`, nil},
		{"invalid-request", 400, `{"error":"missing messages"}`, nil},
		{"malformed-success", 200, `not JSON`, nil},
		{"answer-validation", 200, `{"output_text":"bad answer"}`, func(string) error { return errors.New("bad answer") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, err := chatWithAutoProtocol(context.Background(), ResponsesProvider{BaseURL: server.URL, APIKey: "key", Model: "m", RetryCount: 1}, AIChatMessages{}, tc.validate)
			if err == nil || !reflect.DeepEqual(paths, []string{"/v1/responses", "/v1/responses"}) {
				t.Fatalf("err=%v paths=%v", err, paths)
			}
		})
	}
}

func TestAutoProtocolRecognizesUnsupportedProtocolAndKeepsErrors(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v1/responses" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"unsupported_protocol"}}`))
			return
		}
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"second protocol rejected"}`))
	}))
	defer server.Close()
	provider := ResponsesProvider{BaseURL: server.URL, APIKey: "key", Model: "m"}
	_, err := chatWithAutoProtocol(context.Background(), provider, AIChatMessages{}, nil)
	if err == nil || !strings.Contains(err.Error(), "unsupported_protocol") || !strings.Contains(err.Error(), "second protocol rejected") || len(paths) != 2 {
		t.Fatalf("err=%v paths=%v", err, paths)
	}
}

func TestAutoProtocolCancellationDoesNotSendRequests(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := chatWithAutoProtocol(ctx, ResponsesProvider{BaseURL: server.URL, APIKey: "key", Model: "m"}, AIChatMessages{}, nil)
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("err=%v called=%t", err, called)
	}
}
