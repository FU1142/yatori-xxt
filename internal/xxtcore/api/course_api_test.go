package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCourseListApiUsesCoreRequestBoundary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/courses" || r.URL.RawQuery != "" {
			t.Fatalf("request URL = %s, want /courses without query", r.URL.String())
		}
		if !strings.Contains(r.UserAgent(), "com.chaoxing.mobile") {
			t.Fatalf("user agent = %q", r.UserAgent())
		}
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "ok" {
			t.Fatalf("session cookie = %#v, err = %v", cookie, err)
		}
		_, _ = io.WriteString(w, `{"result":1,"channelList":[]}`)
	}))
	defer server.Close()

	previous := courseListEndpoint
	courseListEndpoint = server.URL + "/courses"
	t.Cleanup(func() { courseListEndpoint = previous })

	cache := &Session{}
	cache.SetCookies([]*http.Cookie{{Name: "session", Value: "ok"}})
	body, err := cache.FetchCourseListContext(context.Background(), 0, nil)
	if err != nil {
		t.Fatalf("FetchCourseListContext: %v", err)
	}
	if body != `{"result":1,"channelList":[]}` {
		t.Fatalf("body = %q", body)
	}
}

func TestCourseListApiRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", maxCourseListResponseBytes+1))
	}))
	defer server.Close()

	previous := courseListEndpoint
	courseListEndpoint = server.URL
	t.Cleanup(func() { courseListEndpoint = previous })

	_, err := (&Session{}).FetchCourseListContext(context.Background(), 0, nil)
	if err == nil || !strings.Contains(err.Error(), "响应过大") {
		t.Fatalf("error = %v, want oversized response error", err)
	}
}

func TestCourseListApiRetriesKnownGeneric404Once(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		if requests == 1 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<html>很抱歉，您所浏览的页面不存在！</html>`)
			return
		}
		_, _ = io.WriteString(w, `{"result":1,"channelList":[]}`)
	}))
	defer server.Close()

	previous := courseListEndpoint
	courseListEndpoint = server.URL
	t.Cleanup(func() { courseListEndpoint = previous })

	body, err := (&Session{}).FetchCourseListContext(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("FetchCourseListContext() error = %v", err)
	}
	if requests != 2 || body != `{"result":1,"channelList":[]}` {
		t.Fatalf("requests=%d body=%q", requests, body)
	}
}

func TestCourseListApiDoesNotRetryOther404(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `<html>unrecognized not found</html>`)
	}))
	defer server.Close()

	previous := courseListEndpoint
	courseListEndpoint = server.URL
	t.Cleanup(func() { courseListEndpoint = previous })

	_, err := (&Session{}).FetchCourseListContext(context.Background(), 1, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("FetchCourseListContext() error = %v, want HTTP 404", err)
	}
	if requests != 1 {
		t.Fatalf("requests=%d, want exactly one", requests)
	}
}
