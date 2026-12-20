package xxt

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestFetchIdentityLogsOriginalErrorResponse(t *testing.T) {
	const body = `{"error":"raw-upstream-identity-error","phone":"18800000000"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Upstream-Trace", "identity-trace")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	restoreIdentityEndpoint(t, server.URL)
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(previous) })
	if _, err := FetchIdentityFromCache(context.Background(), &xxtapi.Session{}); !errors.Is(err, ErrRemoteBusy) {
		t.Fatalf("identity error = %v", err)
	}
	logged := output.String()
	if !strings.Contains(logged, server.URL) || !strings.Contains(logged, body) || !strings.Contains(logged, "status=503") {
		t.Fatalf("identity failure log = %s", logged)
	}
}

func TestFetchIdentityFromCache(t *testing.T) {
	var sawCookie bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie("UID"); err == nil && cookie.Value == "42" {
			sawCookie = true
		}
		http.SetCookie(w, &http.Cookie{Name: "refreshed", Value: "yes"})
		_, _ = w.Write([]byte(`{"result":1,"msg":{"puid":159207828,"phone":"18800000000","uname":"20260001","name":"测试用户","pic":"https://photo.chaoxing.com/p/42_80","schoolname":"测试学校"}}`))
	}))
	defer server.Close()
	restoreIdentityEndpoint(t, server.URL)
	cache := &xxtapi.Session{}
	cache.SetCookies([]*http.Cookie{{Name: "UID", Value: "42"}})
	identity, err := FetchIdentityFromCache(context.Background(), cache)
	if err != nil {
		t.Fatalf("FetchIdentityFromCache: %v", err)
	}
	if !sawCookie || identity.PlatformUserID != "159207828" || identity.CanonicalAccount() != "18800000000" || identity.StudentID != "20260001" || identity.DisplayName != "测试用户" || identity.AvatarURL != "https://photo.chaoxing.com/p/42_80" || identity.SchoolName != "测试学校" {
		t.Fatalf("identity = %#v, sawCookie = %v", identity, sawCookie)
	}
	if !hasCookie(cache.GetCookies(), "refreshed", "yes") {
		t.Fatalf("response cookies not merged: %#v", cache.GetCookies())
	}
}

func TestFetchIdentityDetectsExpiredMalformedAndOversizedResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
		want error
	}{
		{name: "expired", body: `{"result":0,"msg":{}}`, want: ErrSessionExpired},
		{name: "malformed", body: `not-json`, want: ErrRemoteBusy},
		{name: "missing-puid", body: `{"result":1,"msg":{"phone":"18800000000"}}`, want: ErrRemoteBusy},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(test.body)) }))
			defer server.Close()
			restoreIdentityEndpoint(t, server.URL)
			_, err := FetchIdentityFromCache(context.Background(), &xxtapi.Session{})
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxIdentityResponseBytes+1)))
	}))
	defer server.Close()
	restoreIdentityEndpoint(t, server.URL)
	if _, err := FetchIdentityFromCache(context.Background(), &xxtapi.Session{}); err == nil || !strings.Contains(err.Error(), "响应过大") {
		t.Fatalf("oversized error = %v", err)
	}
}

func hasCookie(cookies []*http.Cookie, name, value string) bool {
	for _, cookie := range cookies {
		if cookie != nil && cookie.Name == name && cookie.Value == value {
			return true
		}
	}
	return false
}

func restoreIdentityEndpoint(t *testing.T, endpoint string) {
	t.Helper()
	old := identityEndpoint
	identityEndpoint = endpoint
	t.Cleanup(func() { identityEndpoint = old })
}
