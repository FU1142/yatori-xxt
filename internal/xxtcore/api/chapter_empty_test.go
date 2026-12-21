package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchChapterAcceptsEmptyKnowledge(t *testing.T) {
	old := chapterEndpoint
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"course":{"data":[{"knowledge":{"data":[]}}]}}]}`))
	}))
	defer server.Close()
	chapterEndpoint = server.URL
	t.Cleanup(func() { chapterEndpoint = old })
	_, err := (&Session{}).FetchChapterContext(context.Background(), 1, 2, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFetchChapterRejectsMissingCourse(t *testing.T) {
	old := chapterEndpoint
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	chapterEndpoint = server.URL
	t.Cleanup(func() { chapterEndpoint = old })
	_, err := (&Session{}).FetchChapterContext(context.Background(), 1, 2, 0, nil)
	if err == nil {
		t.Fatal("missing course accepted")
	}
}
