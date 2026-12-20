package xxt

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var (
	ErrInvalidCredentials = errors.New("学习通账号或密码错误")
	ErrRemoteTimeout      = errors.New("学习通响应超时，请稍后重试")
	ErrRemoteBusy         = errors.New("学习通服务繁忙，请稍后重试")
	ErrRiskControl        = errors.New("学习通触发风控，请稍后重试")
)

const loginURL = "https://passport2.chaoxing.com/fanyalogin"
const maxLoginResponseBytes = 1 << 20
const unavailableLoginRetryDelay = time.Second

var (
	loginEndpoint      = loginURL
	newLoginHTTPClient = defaultLoginHTTPClient
)

type loginResponse struct {
	Status *bool  `json:"status"`
	Msg    string `json:"msg"`
	Msg2   string `json:"msg2"`
}

func NewSession(account, password string) *xxtapi.Session {
	return &xxtapi.Session{Name: account, Password: password}
}

func Login(ctx context.Context, cache *xxtapi.Session) error {
	if cache == nil {
		return errors.New("学习通登录缓存为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, cookies, statusCode, err := postLoginWithRetry(ctx, cache)
	if err != nil {
		mapped := normalizeLoginError(err)
		logLoginMapping(ctx, statusCode, err, mapped, body)
		return mapped
	}
	if strings.Contains(body, "很抱歉，您所浏览的页面暂时不能访问！") {
		logLoginMapping(ctx, statusCode, ErrRiskControl, ErrRiskControl, body)
		return ErrRiskControl
	}

	var result loginResponse
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		logLoginMapping(ctx, statusCode, err, ErrRemoteBusy, body)
		return ErrRemoteBusy
	}
	if result.Status != nil && *result.Status {
		cache.SetCookies(cookies)
		return nil
	}
	message := strings.TrimSpace(result.Msg2)
	if message == "" {
		message = strings.TrimSpace(result.Msg)
	}
	if isCredentialError(message) {
		mapped := fmt.Errorf("%w: %s", ErrInvalidCredentials, message)
		logLoginMapping(ctx, statusCode, errors.New(message), ErrInvalidCredentials, body)
		return mapped
	}
	if message != "" {
		logLoginMapping(ctx, statusCode, errors.New(message), ErrRemoteBusy, body)
		return ErrRemoteBusy
	}
	logLoginMapping(ctx, statusCode, errors.New("empty business rejection"), ErrRemoteBusy, body)
	return ErrRemoteBusy
}

func postLoginWithRetry(ctx context.Context, cache *xxtapi.Session) (string, []*http.Cookie, int, error) {
	body, cookies, statusCode, err := postLogin(ctx, cache)
	if err != nil || statusCode != http.StatusOK || !strings.Contains(body, "很抱歉，您所浏览的页面暂时不能访问！") {
		return body, cookies, statusCode, err
	}

	log.Printf("学习通登录暂时无法访问页面，1 秒后重试一次 target=%s upstream_status=%d response_body=%s", loginEndpoint, statusCode, body)
	timer := time.NewTimer(unavailableLoginRetryDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", nil, statusCode, ctx.Err()
	case <-timer.C:
	}
	if err := ctx.Err(); err != nil {
		return "", nil, statusCode, err
	}
	body, cookies, statusCode, err = postLogin(ctx, cache)
	return body, cookies, statusCode, err
}

func postLogin(ctx context.Context, cache *xxtapi.Session) (string, []*http.Cookie, int, error) {
	uname, err := encryptLoginField(cache.Name)
	if err != nil {
		return "", nil, 0, err
	}
	password, err := encryptLoginField(cache.Password)
	if err != nil {
		return "", nil, 0, err
	}

	client := newLoginHTTPClient(cache)
	form := url.Values{
		"fid":               {"-1"},
		"uname":             {uname},
		"password":          {password},
		"refer":             {"http%3A%2F%2Fi.mooc.chaoxing.com"},
		"t":                 {"true"},
		"forbidotherlogin":  {"0"},
		"validate":          {""},
		"doubleFactorLogin": {"0"},
		"independentId":     {"0"},
		"independentNameId": {"0"},
	}
	requestBody := []byte(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginEndpoint, strings.NewReader(string(requestBody)))
	if err != nil {
		return "", nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))

	resp, err := client.Do(req)
	if err != nil {
		logUpstreamFailure(ctx, req, nil, requestBody, nil, err)
		return "", nil, 0, err
	}
	captureFailureBody(ctx, req, resp, requestBody)
	defer resp.Body.Close()
	body, err := readLimitedLoginBody(resp.Body)
	if err != nil {
		logAuthProtocolFailure(ctx, "login.read", req.URL.String(), resp.StatusCode, body, err)
		return string(body), nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 500 {
		return string(body), nil, resp.StatusCode, ErrRemoteBusy
	}
	if resp.StatusCode >= 400 {
		return string(body), nil, resp.StatusCode, fmt.Errorf("学习通登录失败，状态码: %d", resp.StatusCode)
	}
	return string(body), resp.Cookies(), resp.StatusCode, nil
}

func defaultLoginHTTPClient(cache *xxtapi.Session) *http.Client {
	return &http.Client{
		Transport: newLoginTransport(cache),
		Timeout:   15 * time.Second,
	}
}

func newLoginTransport(_ *xxtapi.Session) *http.Transport {
	return http.DefaultTransport.(*http.Transport).Clone()
}

func readLimitedLoginBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxLoginResponseBytes+1))
	if err != nil {
		return data, err
	}
	if len(data) > maxLoginResponseBytes {
		return data, errors.New("学习通登录响应过大")
	}
	return data, nil
}

func encryptLoginField(value string) (string, error) {
	key := []byte(xxtapi.KEY)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad([]byte(value), block.BlockSize())
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, key).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(src []byte, blockSize int) []byte {
	padding := blockSize - len(src)%blockSize
	return append(src, bytes.Repeat([]byte{byte(padding)}, padding)...)
}

func normalizeLoginError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrRemoteTimeout) {
		return ErrRemoteTimeout
	}
	if errors.Is(err, ErrRemoteBusy) || errors.Is(err, ErrRiskControl) || errors.Is(err, ErrInvalidCredentials) {
		return err
	}
	text := strings.ToLower(strings.TrimSpace(err.Error()))
	if strings.Contains(text, "timeout") || strings.Contains(text, "deadline exceeded") {
		return ErrRemoteTimeout
	}
	return err
}

func isCredentialError(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" {
		return false
	}
	return strings.Contains(message, "密码错误") ||
		(strings.Contains(message, "密码") && (strings.Contains(message, "账号") || strings.Contains(message, "用户名") || strings.Contains(message, "帐号")))
}

func logLoginMapping(_ context.Context, statusCode int, upstreamErr, mappedErr error, body string) {
	log.Printf("学习通登录错误映射 target=%s upstream_status=%d upstream_error_type=%T upstream_error=%v mapped_error=%q response_body=%s", loginEndpoint, statusCode, upstreamErr, upstreamErr, mappedErr.Error(), body)
}
