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

	"github.com/yatori-dev/yatori-xxt/internal/config"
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
		got, err := NormalizeAIURL(input, config.Responses)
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

	got, err := Chat(context.Background(), config.AppConfig{AIBaseURL: server.URL, AIKey: "secret", AIModel: "model", AIProtocol: config.Responses}, AIChatMessages{Messages: []Message{{Role: "user", Content: "题目"}}})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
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
	got, err := Chat(context.Background(), config.AppConfig{AIBaseURL: server.URL + "/v1/chat/completions", AIKey: "key", AIModel: "model", AIProtocol: config.ChatCompletions}, messages)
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

func TestExplicitProtocolNoFallbackOrRedirect(t *testing.T) {
	for _, status := range []int{404, 302, 500} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
				t.Errorf("unexpected request path %s", r.URL.Path)
			}
			calls.Add(1)
			w.Header().Set("Location", "/v1/responses")
			w.WriteHeader(status)
		}))
		_, err := Chat(t.Context(), config.AppConfig{AIBaseURL: server.URL + "/v1/responses", AIProtocol: config.ChatCompletions, AIModel: "m"}, AIChatMessages{})
		server.Close()
		if err == nil || calls.Load() != 1 {
			t.Fatalf("status=%d calls=%d err=%v", status, calls.Load(), err)
		}
	}
}

func TestRejectLargeAndPartialResponses(t *testing.T) {
	for _, large := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if large {
				_, _ = w.Write([]byte(strings.Repeat("x", 4<<20+1)))
				return
			}
			w.Header().Set("Content-Length", "99")
			_, _ = w.Write([]byte("partial"))
		}))
		_, err := Chat(t.Context(), config.AppConfig{AIBaseURL: server.URL, AIProtocol: config.Responses, AIModel: "m"}, AIChatMessages{})
		server.Close()
		if err == nil || (large && !strings.Contains(err.Error(), "4 MiB")) {
			t.Fatalf("large=%t err=%v", large, err)
		}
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
	_, err := Chat(ctx, config.AppConfig{AIBaseURL: server.URL, AIKey: "key", AIModel: "m", AIProtocol: config.Responses}, AIChatMessages{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Chat() error = %v, want context deadline exceeded", err)
	}
}
