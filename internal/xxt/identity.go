package xxt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

const maxIdentityResponseBytes = 1 << 20

var identityEndpoint = "https://sso.chaoxing.com/apis/login/userLogin4Uname.do"

var ErrSessionExpired = errors.New("学习通登录状态已失效，请重新扫码")

type Identity struct {
	PlatformUserID string
	Phone          string
	StudentID      string
	DisplayName    string
	AvatarURL      string
	SchoolName     string
}

func (i Identity) CanonicalAccount() string {
	for _, value := range []string{i.Phone, i.StudentID, i.PlatformUserID} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func FetchIdentityFromCache(ctx context.Context, cache *xxtapi.Session) (*Identity, error) {
	if cache == nil {
		return nil, errors.New("学习通登录缓存为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, identityEndpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))
	for _, cookie := range cache.GetCookies() {
		if cookie != nil {
			req.AddCookie(cookie)
		}
	}
	resp, err := (&http.Client{Transport: NewHTTPClient(cache).Transport, Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		logUpstreamFailure(ctx, req, nil, nil, nil, err)
		return nil, normalizeLoginError(err)
	}
	captureFailureBody(ctx, req, resp, nil)
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return nil, ErrRemoteBusy
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("学习通身份接口状态码异常: %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIdentityResponseBytes+1))
	if err != nil {
		logAuthProtocolFailure(ctx, "identity.read", req.URL.String(), resp.StatusCode, body, err)
		return nil, err
	}
	if len(body) > maxIdentityResponseBytes {
		logAuthProtocolFailure(ctx, "identity.response_size", req.URL.String(), resp.StatusCode, body, errors.New("学习通身份响应过大"))
		return nil, errors.New("学习通身份响应过大")
	}
	var parsed struct {
		Result any `json:"result"`
		Msg    struct {
			PUID       any    `json:"puid"`
			Phone      any    `json:"phone"`
			StudentID  any    `json:"uname"`
			Name       string `json:"name"`
			AvatarURL  string `json:"pic"`
			SchoolName string `json:"schoolname"`
		} `json:"msg"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		logAuthProtocolFailure(ctx, "identity.decode", req.URL.String(), resp.StatusCode, body, err)
		return nil, ErrRemoteBusy
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		logAuthProtocolFailure(ctx, "identity.trailing_json", req.URL.String(), resp.StatusCode, body, err)
		return nil, ErrRemoteBusy
	}
	if !truthyResult(parsed.Result) {
		logAuthProtocolFailure(ctx, "identity.session", req.URL.String(), resp.StatusCode, body, ErrSessionExpired)
		return nil, ErrSessionExpired
	}
	identity := &Identity{
		PlatformUserID: anyString(parsed.Msg.PUID),
		Phone:          anyString(parsed.Msg.Phone),
		StudentID:      anyString(parsed.Msg.StudentID),
		DisplayName:    strings.TrimSpace(parsed.Msg.Name),
		AvatarURL:      strings.TrimSpace(parsed.Msg.AvatarURL),
		SchoolName:     strings.TrimSpace(parsed.Msg.SchoolName),
	}
	if identity.PlatformUserID == "" || identity.CanonicalAccount() == "" {
		logAuthProtocolFailure(ctx, "identity.missing_fields", req.URL.String(), resp.StatusCode, body, ErrRemoteBusy)
		return nil, ErrRemoteBusy
	}
	mergeResponseCookies(cache, resp.Cookies())
	return identity, nil
}

func truthyResult(value any) bool {
	switch result := value.(type) {
	case json.Number:
		number, err := result.Float64()
		return err == nil && number != 0
	case float64:
		return result != 0
	case string:
		result = strings.TrimSpace(strings.ToLower(result))
		return result != "" && result != "0" && result != "false"
	case bool:
		return result
	default:
		return false
	}
}

func anyString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	if number, ok := value.(json.Number); ok {
		return strings.TrimSpace(number.String())
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
