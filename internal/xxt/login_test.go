package xxt

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestDefaultLoginHTTPClientRejectsUntrustedTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := defaultLoginHTTPClient(&xxtapi.Session{})
	defer client.CloseIdleConnections()
	response, err := client.Get(server.URL)
	if response != nil {
		response.Body.Close()
	}
	var certificateError *tls.CertificateVerificationError
	if !errors.As(err, &certificateError) {
		t.Fatalf("untrusted TLS error = %v, want certificate verification failure", err)
	}
}

func TestNewLoginTransportDoesNotDisableTLS(t *testing.T) {
	transport := newLoginTransport(&xxtapi.Session{})
	if transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("login transport disables TLS verification")
	}
}

func TestLoginSuccessStoresCookies(t *testing.T) {
	server := loginTestServer(t, http.StatusOK, `{"status":true}`, []*http.Cookie{{Name: "jrose", Value: "ok"}})
	cache := NewSession("18800000000", "secret")

	if err := Login(context.Background(), cache); err != nil {
		t.Fatalf("Login error: %v", err)
	}
	cookies := cache.GetCookies()
	if len(cookies) != 1 || cookies[0].Name != "jrose" || cookies[0].Value != "ok" {
		t.Fatalf("cookies = %#v, want login cookie", cookies)
	}
	if got := server.lastMethod(); got != http.MethodPost {
		t.Fatalf("method = %q, want POST", got)
	}
}

func TestLoginMapsCredentialError(t *testing.T) {
	for _, message := range []string{"账号或密码错误", "学习通账号或密码错误", "用户名或密码错误", "密码错误"} {
		t.Run(message, func(t *testing.T) {
			server := loginTestServer(t, http.StatusOK, `{"status":false,"msg2":"`+message+`"}`, nil)
			err := Login(context.Background(), NewSession("18800000000", "bad"))
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("Login err = %v, want ErrInvalidCredentials", err)
			}
			if got := server.requests(); got != 1 {
				t.Fatalf("requests = %d, credential errors must not be retried", got)
			}
		})
	}
}

func TestLoginMapsRemoteFailures(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		want     error
		message  string
		requests int
	}{
		{name: "busy invalid json", status: http.StatusOK, body: "<html></html>", want: ErrRemoteBusy, requests: 1},
		{name: "unknown business rejection", status: http.StatusOK, body: `{"status":false,"msg2":"未知登录错误"}`, want: ErrRemoteBusy, requests: 1},
		{name: "server error", status: http.StatusInternalServerError, body: "很抱歉，您所浏览的页面暂时不能访问！", want: ErrRemoteBusy, requests: 1},
		{name: "non-200 page", status: http.StatusCreated, body: "很抱歉，您所浏览的页面暂时不能访问！", want: ErrRiskControl, requests: 1},
		{name: "oversized response", status: http.StatusOK, body: strings.Repeat("a", maxLoginResponseBytes+1), message: "响应过大", requests: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := loginTestServer(t, tt.status, tt.body, nil)
			err := Login(context.Background(), NewSession("18800000000", "secret"))
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Login err = %v, want %v", err, tt.want)
			}
			if tt.message != "" && (err == nil || !strings.Contains(err.Error(), tt.message)) {
				t.Fatalf("Login err = %v, want %q", err, tt.message)
			}
			if got := server.requests(); got != tt.requests {
				t.Fatalf("requests = %d, want %d", got, tt.requests)
			}
		})
	}
}

func TestLoginRetriesRiskControlPageOnce(t *testing.T) {
	server := loginSequenceTestServer(t, []loginTestResponse{
		{status: http.StatusOK, body: "<html>很抱歉，您所浏览的页面暂时不能访问！</html>"},
		{status: http.StatusOK, body: `{"status":true}`, cookies: []*http.Cookie{{Name: "jrose", Value: "ok"}}},
	})

	cache := NewSession("18800000000", "secret")
	if err := Login(context.Background(), cache); err != nil {
		t.Fatalf("Login error: %v", err)
	}
	if got := server.requests(); got != 2 {
		t.Fatalf("requests = %d, want one retry", got)
	}
	if cookies := cache.GetCookies(); len(cookies) != 1 || cookies[0].Value != "ok" {
		t.Fatalf("cookies = %#v, want successful retry cookie", cookies)
	}
}

func TestLoginRiskControlPageRetriesAtMostOnce(t *testing.T) {
	server := loginSequenceTestServer(t, []loginTestResponse{
		{status: http.StatusOK, body: "<html>很抱歉，您所浏览的页面暂时不能访问！</html>"},
		{status: http.StatusOK, body: "<html>很抱歉，您所浏览的页面暂时不能访问！</html>"},
		{status: http.StatusOK, body: `{"status":true}`},
	})

	err := Login(context.Background(), NewSession("18800000000", "secret"))
	if !errors.Is(err, ErrRiskControl) {
		t.Fatalf("Login err = %v, want ErrRiskControl", err)
	}
	if got := server.requests(); got != 2 {
		t.Fatalf("requests = %d, want at most two attempts", got)
	}
}

func TestLoginReturnsRetryCredentialError(t *testing.T) {
	server := loginSequenceTestServer(t, []loginTestResponse{
		{status: http.StatusOK, body: "很抱歉，您所浏览的页面暂时不能访问！"},
		{status: http.StatusOK, body: `{"status":false,"msg2":"账号或密码错误"}`},
		{status: http.StatusOK, body: `{"status":true}`},
	})
	if err := Login(context.Background(), NewSession("18800000000", "bad")); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login err = %v, want retry's credential error", err)
	}
	if got := server.requests(); got != 2 {
		t.Fatalf("requests = %d, want two attempts", got)
	}
}

func TestLoginCancellationPreventsRetry(t *testing.T) {
	server := loginTestServer(t, http.StatusOK, "很抱歉，您所浏览的页面暂时不能访问！", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newLoginHTTPClient = func(*xxtapi.Session) *http.Client {
		return &http.Client{Transport: &loginCancellationTransport{base: server.Client().Transport, cancel: cancel}}
	}
	if err := Login(ctx, NewSession("18800000000", "secret")); !errors.Is(err, context.Canceled) {
		t.Fatalf("Login err = %v, want context.Canceled", err)
	}
	if got := server.requests(); got != 1 {
		t.Fatalf("requests = %d, canceled retry must not send another request", got)
	}
}

func TestLoginDeadlineDuringRetryWait(t *testing.T) {
	server := loginTestServer(t, http.StatusOK, "很抱歉，您所浏览的页面暂时不能访问！", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if err := Login(ctx, NewSession("18800000000", "secret")); !errors.Is(err, ErrRemoteTimeout) {
		t.Fatalf("Login err = %v, want ErrRemoteTimeout", err)
	}
	if got := server.requests(); got > 1 {
		t.Fatalf("requests = %d, deadline must prevent retry", got)
	}
}

type loginCancellationTransport struct {
	base   http.RoundTripper
	cancel context.CancelFunc
}

func (t *loginCancellationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil {
		resp.Body = &loginCancelOnCloseBody{ReadCloser: resp.Body, cancel: t.cancel}
	}
	return resp, err
}

type loginCancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *loginCancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func TestNormalizeLoginErrorMapsTimeoutText(t *testing.T) {
	err := normalizeLoginError(errors.New("request timeout"))
	if !errors.Is(err, ErrRemoteTimeout) {
		t.Fatalf("normalizeLoginError = %v, want ErrRemoteTimeout", err)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	return parsed
}

type loginServer struct {
	*httptest.Server
	method string
	count  atomic.Int32
}

type loginTestResponse struct {
	status  int
	body    string
	cookies []*http.Cookie
}

func loginTestServer(t *testing.T, status int, body string, cookies []*http.Cookie) *loginServer {
	t.Helper()
	return loginSequenceTestServer(t, []loginTestResponse{{status: status, body: body, cookies: cookies}})
}

func loginSequenceTestServer(t *testing.T, responses []loginTestResponse) *loginServer {
	t.Helper()
	state := &loginServer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.method = r.Method
		count := int(state.count.Add(1))
		response := responses[len(responses)-1]
		if count <= len(responses) {
			response = responses[count-1]
		}
		for _, cookie := range response.cookies {
			http.SetCookie(w, cookie)
		}
		w.WriteHeader(response.status)
		_, _ = w.Write([]byte(response.body))
	}))
	state.Server = server
	t.Cleanup(server.Close)

	origEndpoint := loginEndpoint
	origClient := newLoginHTTPClient
	loginEndpoint = server.URL
	newLoginHTTPClient = func(*xxtapi.Session) *http.Client {
		client := server.Client()
		client.Timeout = 2 * time.Second
		return client
	}
	t.Cleanup(func() {
		loginEndpoint = origEndpoint
		newLoginHTTPClient = origClient
	})
	return state
}

func (s *loginServer) lastMethod() string {
	return s.method
}

func (s *loginServer) requests() int {
	return int(s.count.Load())
}
