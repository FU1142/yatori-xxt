package xxt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQRLoginCanceledPoll(t *testing.T) {
	var logs strings.Builder
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		cancel()
		<-r.Context().Done()
	}))
	defer server.Close()
	restoreQREndpoints(t, server.URL)
	q := &QRLogin{client: server.Client(), uuid: "test", enc: "test"}
	if _, err := q.Poll(ctx); !errors.Is(err, context.Canceled) || logs.Len() != 0 {
		t.Fatalf("canceled poll: err=%v logs=%s", err, logs.String())
	}
}

func TestQRLoginProtocolAndStatusMapping(t *testing.T) {
	var statusBody atomic.Value
	statusBody.Store(`{"status":false,"type":"0"}`)
	var activationCookie, pollCookie atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			http.SetCookie(w, &http.Cookie{Name: "qr-session", Value: "secret", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
			_, _ = w.Write([]byte(`<input id="uuid" value="uuid-value"><input id="enc" value="enc-value">`))
		case "/createqr":
			if cookie, err := r.Cookie("qr-session"); err == nil && cookie.Value == "secret" {
				activationCookie.Store(true)
			}
			if r.URL.Query().Get("uuid") != "uuid-value" || r.URL.Query().Get("fid") != "-1" {
				t.Errorf("createqr query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte("qr"))
		case "/getauthstatus":
			if cookie, err := r.Cookie("qr-session"); err == nil && cookie.Value == "secret" {
				pollCookie.Store(true)
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("uuid") != "uuid-value" || r.Form.Get("enc") != "enc-value" {
				t.Errorf("poll form = %#v, err = %v", r.Form, err)
			}
			_, _ = w.Write([]byte(statusBody.Load().(string)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restoreQREndpoints(t, server.URL)

	login, err := NewQRLogin(context.Background())
	if err != nil {
		t.Fatalf("NewQRLogin: %v", err)
	}
	if !activationCookie.Load() {
		t.Fatal("createqr did not reuse login cookie jar")
	}
	if content := login.Content(); !strings.HasPrefix(content, server.URL+"/toauthlogin?") || !strings.Contains(content, "uuid=uuid-value") || !strings.Contains(content, "enc=enc-value") {
		t.Fatalf("content = %q", content)
	}

	tests := []struct {
		body, status, name string
	}{
		{`{"status":false,"type":"0"}`, "pending", ""},
		{`{"status":false,"type":"4","nickname":"扫码用户"}`, "scanned", "扫码用户"},
		{`{"status":true}`, "confirmed", ""},
		{`{"status":false,"type":"2"}`, "expired", ""},
		{`{"status":false,"type":"1"}`, "failed", ""},
	}
	for _, test := range tests {
		statusBody.Store(test.body)
		login.lastPolled = time.Time{}
		status, pollErr := login.Poll(context.Background())
		if pollErr != nil {
			t.Fatalf("Poll(%s): %v", test.status, pollErr)
		}
		if status.Status != test.status || status.ScannedName != test.name {
			t.Fatalf("Poll(%s) = %#v", test.status, status)
		}
	}
	if !pollCookie.Load() {
		t.Fatal("getauthstatus did not reuse login cookie jar")
	}
	cookies := login.Cache().GetCookies()
	if len(cookies) != 1 || cookies[0].Name != "qr-session" || cookies[0].Domain == "" || cookies[0].Path != "/" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("preserved cookies = %#v", cookies)
	}
}

func TestQRLoginRejectsMalformedAndOversizedResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			_, _ = w.Write([]byte(`<input id="uuid" value="u"><input id="enc" value="e">`))
		case "/createqr":
			_, _ = w.Write([]byte("ok"))
		case "/getauthstatus":
			_, _ = w.Write([]byte("not-json"))
		}
	}))
	defer server.Close()
	restoreQREndpoints(t, server.URL)
	login, err := NewQRLogin(context.Background())
	if err != nil {
		t.Fatalf("NewQRLogin: %v", err)
	}
	if _, err := login.Poll(context.Background()); !errors.Is(err, ErrRemoteBusy) {
		t.Fatalf("malformed poll error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxQRResponseBytes+1)))
	}))
	defer oversized.Close()
	restoreQREndpoints(t, oversized.URL)
	if _, err := NewQRLogin(context.Background()); err == nil || !strings.Contains(err.Error(), "响应过大") {
		t.Fatalf("oversized response error = %v", err)
	}
}

func TestQRLoginHonorsContextTimeoutAndTLSVerification(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`<input id="uuid" value="u"><input id="enc" value="e">`))
	}))
	defer slow.Close()
	restoreQREndpoints(t, slow.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := NewQRLogin(ctx); !errors.Is(err, ErrRemoteTimeout) {
		t.Fatalf("timeout error = %v", err)
	}

	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `<input id="uuid" value="u"><input id="enc" value="e">`)
	}))
	defer tlsServer.Close()
	restoreQREndpoints(t, tlsServer.URL)
	if _, err := NewQRLogin(context.Background()); err == nil {
		t.Fatal("self-signed TLS certificate was accepted")
	}
}

func TestParseQRKeysRequiresBothValues(t *testing.T) {
	uuid, enc, err := parseQRKeys([]byte(`<html><input value="e" id="enc"><input value="u" id="uuid"></html>`))
	if err != nil || uuid != "u" || enc != "e" {
		t.Fatalf("parseQRKeys = %q, %q, %v", uuid, enc, err)
	}
	if _, _, err := parseQRKeys([]byte(`<input id="uuid" value="u">`)); !errors.Is(err, ErrRemoteBusy) {
		t.Fatalf("missing enc error = %v", err)
	}
}

func restoreQREndpoints(t *testing.T, baseURL string) {
	t.Helper()
	oldLogin, oldCreate, oldStatus, oldContent := qrLoginPageEndpoint, qrCreateEndpoint, qrStatusEndpoint, qrContentEndpoint
	qrLoginPageEndpoint = baseURL + "/login"
	qrCreateEndpoint = baseURL + "/createqr"
	qrStatusEndpoint = baseURL + "/getauthstatus"
	qrContentEndpoint = baseURL + "/toauthlogin"
	t.Cleanup(func() {
		qrLoginPageEndpoint, qrCreateEndpoint, qrStatusEndpoint, qrContentEndpoint = oldLogin, oldCreate, oldStatus, oldContent
	})
}
