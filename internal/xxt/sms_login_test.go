package xxt

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDefaultSMSLoginHTTPClientRejectsUntrustedTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	client := defaultSMSLoginHTTPClient(jar, nil)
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

func TestSMSLoginSendCodeRequest(t *testing.T) {
	fixed := time.Date(2026, 8, 3, 4, 5, 6, 789000000, time.UTC)
	var received url.Values
	server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/sendcaptcha" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		received = r.PostForm
		_, _ = io.WriteString(w, `{"status":true}`)
	}))
	setSMSLoginTestGlobals(t, server, fixed)

	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if err := login.SendCode(context.Background(), "18800000000"); err != nil {
		t.Fatalf("SendCode: %v", err)
	}
	if got := received.Get("to"); got != "18800000000" {
		t.Fatalf("to = %q", got)
	}
	if got := received.Get("countrycode"); got != "86" {
		t.Fatalf("countrycode = %q", got)
	}
	if values, ok := received["type"]; ok {
		t.Fatalf("type = %#v, want omitted for text SMS", values)
	}
	wantTime := "1785729906789"
	if got := received.Get("time"); got != wantTime {
		t.Fatalf("time = %q, want %q", got, wantTime)
	}
	if got, want := received.Get("enc"), "79ec5196d48265a22d58b0ab56b216ce"; got != want {
		t.Fatalf("enc = %q, want %q", got, want)
	}
}

func TestSMSLoginSendCodeMapsResponses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "business rejection", status: http.StatusOK, body: `{"status":false,"mes":"发送失败"}`, want: ErrSMSCodeRejected},
		{name: "risk control", status: http.StatusOK, body: `{"status":false,"mes":"操作频繁"}`, want: ErrRiskControl},
		{name: "rate limited", status: http.StatusTooManyRequests, body: "limited", want: ErrRiskControl},
		{name: "gateway timeout", status: http.StatusGatewayTimeout, body: "timeout", want: ErrRemoteTimeout},
		{name: "server busy", status: http.StatusBadGateway, body: "busy", want: ErrRemoteBusy},
		{name: "invalid json", status: http.StatusOK, body: "<html>", want: ErrSMSProtocol},
		{name: "missing status", status: http.StatusOK, body: `{}`, want: ErrSMSProtocol},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
			login, err := NewSMSLogin()
			if err != nil {
				t.Fatalf("NewSMSLogin: %v", err)
			}
			if err := login.SendCode(context.Background(), "18800000000"); !errors.Is(err, tt.want) {
				t.Fatalf("SendCode error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSMSLoginSendCodeRejectsOversizedResponse(t *testing.T) {
	server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("a", maxSMSLoginResponseBytes+1))
	}))
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if err := login.SendCode(context.Background(), "18800000000"); !errors.Is(err, ErrSMSProtocol) {
		t.Fatalf("SendCode error = %v, want ErrSMSProtocol", err)
	}
}

func TestSMSLoginSendCodeMapsTimeout(t *testing.T) {
	server := newSMSLoginTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if err := login.SendCode(ctx, "18800000000"); !errors.Is(err, ErrRemoteTimeout) {
		t.Fatalf("SendCode error = %v, want ErrRemoteTimeout", err)
	}
}

func TestSMSLoginRequestAndTypeOneCompletion(t *testing.T) {
	var loginForm url.Values
	var completionCookie string
	server := newSMSLoginTestServer(t, nil)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v11/loginregister":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			loginForm = r.PostForm
			http.SetCookie(w, &http.Cookie{Name: "passport", Value: "first", Path: "/"})
			_, _ = io.WriteString(w, `{"status":true,"type":1,"url":"`+server.URL+`/sso/complete"}`)
		case "/sso/complete":
			if r.Method != http.MethodPost {
				t.Errorf("completion method = %s, want POST", r.Method)
			}
			if cookie, err := r.Cookie("passport"); err == nil {
				completionCookie = cookie.Value
			}
			http.SetCookie(w, &http.Cookie{Name: "sso", Value: "second", Path: "/"})
			_, _ = io.WriteString(w, `{"result":1,"msg":{"puid":"100"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))

	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	cache, err := login.Login(context.Background(), "18800000000", "123456")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if got := loginForm.Get("countrycode"); got != "86" {
		t.Fatalf("countrycode = %q", got)
	}
	if got := loginForm.Get("loginType"); got != "2" {
		t.Fatalf("loginType = %q", got)
	}
	if got := loginForm.Get("roleSelect"); got != "true" {
		t.Fatalf("roleSelect = %q", got)
	}
	if got := loginForm.Get("entype"); got != "1" {
		t.Fatalf("entype = %q", got)
	}
	plain := decryptSMSLoginInfo(t, loginForm.Get("logininfo"))
	if plain["uname"] != "18800000000" || plain["code"] != "123456" {
		t.Fatalf("logininfo = %#v", plain)
	}
	if completionCookie != "first" {
		t.Fatalf("completion cookie = %q", completionCookie)
	}
	cookies := cache.GetCookies()
	if !hasSMSCookie(cookies, "passport", "first") || !hasSMSCookie(cookies, "sso", "second") {
		t.Fatalf("cache cookies = %#v", cookies)
	}
}

func TestSMSLoginMapsPassportTypes(t *testing.T) {
	for _, passportType := range []int{2, 3} {
		t.Run(strconv.Itoa(passportType), func(t *testing.T) {
			server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"status":true,"type":`+strconv.Itoa(passportType)+`}`)
			}))
			setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
			login, err := NewSMSLogin()
			if err != nil {
				t.Fatalf("NewSMSLogin: %v", err)
			}
			if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, ErrSMSLoginUnsupported) {
				t.Fatalf("Login error = %v, want ErrSMSLoginUnsupported", err)
			}
		})
	}
}

func TestSMSLoginMapsRejections(t *testing.T) {
	tests := []struct {
		name string
		body string
		want error
	}{
		{name: "invalid code", body: `{"status":false,"mes":"验证码错误"}`, want: ErrInvalidSMSCode},
		{name: "risk control", body: `{"status":false,"mes":"操作过于频繁"}`, want: ErrRiskControl},
		{name: "ordinary rejection", body: `{"status":false,"mes":"账号不可用"}`, want: ErrSMSLoginRejected},
		{name: "protocol", body: "not-json", want: ErrSMSProtocol},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.body)
			}))
			setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
			login, err := NewSMSLogin()
			if err != nil {
				t.Fatalf("NewSMSLogin: %v", err)
			}
			if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, tt.want) {
				t.Fatalf("Login error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSMSLoginMapsHTTPBusyAndRejectsUnexpectedContinuation(t *testing.T) {
	t.Run("HTTP busy", func(t *testing.T) {
		server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "busy")
		}))
		setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
		login, err := NewSMSLogin()
		if err != nil {
			t.Fatalf("NewSMSLogin: %v", err)
		}
		if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, ErrRemoteBusy) {
			t.Fatalf("Login error = %v, want ErrRemoteBusy", err)
		}
	})

	t.Run("unexpected continuation", func(t *testing.T) {
		server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"status":true,"type":1,"url":"https://example.invalid/complete"}`)
		}))
		setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
		login, err := NewSMSLogin()
		if err != nil {
			t.Fatalf("NewSMSLogin: %v", err)
		}
		if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, ErrSMSProtocol) {
			t.Fatalf("Login error = %v, want ErrSMSProtocol", err)
		}
	})
}

func TestSMSLoginMapsFinalWebConfirmation(t *testing.T) {
	server := newSMSLoginTestServer(t, nil)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v11/loginregister" {
			_, _ = io.WriteString(w, `{"status":true,"type":1,"url":"`+server.URL+`/complete"}`)
			return
		}
		_, _ = io.WriteString(w, `{"result":0,"errorCode":-5,"errorMsg":"confirm","msg":{"url":"https://example.invalid"}}`)
	})
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, ErrSMSLoginUnsupported) {
		t.Fatalf("Login error = %v, want ErrSMSLoginUnsupported", err)
	}
}

func TestSMSLoginPreservesCancellation(t *testing.T) {
	server := newSMSLoginTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if _, err := login.Login(ctx, "18800000000", "123456"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Login error = %v, want context.Canceled", err)
	}
}

func TestSMSLoginRetainsCompleteBusinessRejection(t *testing.T) {
	server := newSMSLoginTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":false,"mes":"18800000000 123456 secret-upstream-body"}`)
	}))
	setSMSLoginTestGlobals(t, server, time.UnixMilli(1))
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(previous) })
	login, err := NewSMSLogin()
	if err != nil {
		t.Fatalf("NewSMSLogin: %v", err)
	}
	if _, err := login.Login(context.Background(), "18800000000", "123456"); !errors.Is(err, ErrSMSLoginRejected) {
		t.Fatalf("Login error = %v, want business rejection", err)
	}
	if !strings.Contains(output.String(), "stage=passport") {
		t.Fatalf("login rejection was not logged: %s", output.String())
	}
	for _, diagnostic := range []string{"18800000000", "123456", "secret-upstream-body"} {
		if !strings.Contains(output.String(), diagnostic) {
			t.Fatalf("log omitted diagnostic value %q: %s", diagnostic, output.String())
		}
	}
}

func newSMSLoginTestServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	server := httptest.NewUnstartedServer(handler)
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func setSMSLoginTestGlobals(t *testing.T, server *httptest.Server, now time.Time) {
	t.Helper()
	originalCodeEndpoint := smsCodeEndpoint
	originalLoginEndpoint := smsLoginEndpoint
	originalNow := smsNow
	originalClient := newSMSLoginHTTPClient
	smsCodeEndpoint = server.URL + "/api/sendcaptcha"
	smsLoginEndpoint = server.URL + "/v11/loginregister?cx_xxt_passport=json"
	smsNow = func() time.Time { return now }
	newSMSLoginHTTPClient = func(jar http.CookieJar, redirect func(*http.Request, []*http.Request) error) *http.Client {
		client := server.Client()
		client.Jar = jar
		client.CheckRedirect = redirect
		client.Timeout = 2 * time.Second
		return client
	}
	t.Cleanup(func() {
		smsCodeEndpoint = originalCodeEndpoint
		smsLoginEndpoint = originalLoginEndpoint
		smsNow = originalNow
		newSMSLoginHTTPClient = originalClient
	})
}

func decryptSMSLoginInfo(t *testing.T, encoded string) map[string]string {
	t.Helper()
	ciphertext, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("DecodeString: %v", err)
	}
	block, err := aes.NewCipher([]byte(smsLoginEncryptKey))
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	if len(ciphertext) == 0 || len(ciphertext)%block.BlockSize() != 0 {
		t.Fatalf("invalid ciphertext length %d", len(ciphertext))
	}
	plain := make([]byte, len(ciphertext))
	for start := 0; start < len(ciphertext); start += block.BlockSize() {
		block.Decrypt(plain[start:start+block.BlockSize()], ciphertext[start:start+block.BlockSize()])
	}
	padding := int(plain[len(plain)-1])
	if padding <= 0 || padding > block.BlockSize() || padding > len(plain) {
		t.Fatalf("invalid padding %d", padding)
	}
	plain = plain[:len(plain)-padding]
	var result map[string]string
	if err := json.Unmarshal(plain, &result); err != nil {
		t.Fatalf("Unmarshal logininfo: %v", err)
	}
	return result
}

func hasSMSCookie(cookies []*http.Cookie, name, value string) bool {
	for _, cookie := range cookies {
		if cookie != nil && cookie.Name == name && cookie.Value == value {
			return true
		}
	}
	return false
}
