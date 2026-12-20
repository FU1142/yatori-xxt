package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

type CardResponseError struct {
	Operation   string
	Kind        string
	StatusCode  int
	FinalURL    string
	ContentType string
	Body        string
	Cause       error
}

func (e *CardResponseError) Error() string {
	detail := ""
	if e.Cause != nil {
		detail = ": " + e.Cause.Error()
	}
	return fmt.Sprintf("%s: %s (HTTP %d, URL %s, Content-Type %s)%s; 响应: %s", e.Operation, e.Kind, e.StatusCode, e.FinalURL, e.ContentType, detail, e.Body)
}
func (e *CardResponseError) Unwrap() error { return e.Cause }

func (cache *Session) fetchCardResource(ctx context.Context, client *http.Client, req *http.Request, retries int, operation string, card bool) (string, error) {
	if retries > 3 {
		retries = 3
	}
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if attempt > 0 {
			if err := waitForRetry(ctx, time.Duration(1<<(attempt-1))*250*time.Millisecond); err != nil {
				return "", err
			}
		}
		res, err := client.Do(req.Clone(ctx))
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", operation, err)
			continue
		}
		body, readErr := io.ReadAll(res.Body)
		res.Body.Close()
		finalURL := req.URL.String()
		if res.Request != nil && res.Request.URL != nil {
			finalURL = res.Request.URL.String()
		}
		responseErr := &CardResponseError{Operation: operation, StatusCode: res.StatusCode, FinalURL: finalURL, ContentType: res.Header.Get("Content-Type"), Body: string(body), Cause: readErr}
		retryable := false
		switch {
		case readErr != nil:
			responseErr.Kind = "读取响应失败"
			retryable = true
		case strings.Contains(string(body), "请输入验证码") || strings.Contains(string(body), "请输入图片中的验证码") || strings.Contains(string(body), "invalid_verify"):
			responseErr.Kind = "触发验证码"
		case strings.Contains(finalURL, "passport2.chaoxing.com/login") || strings.Contains(string(body), `id="phoneLogin"`) || strings.Contains(string(body), `id="loginForm"`):
			responseErr.Kind = "学习通会话失效，返回登录页"
		case res.StatusCode < 200 || res.StatusCode >= 300:
			responseErr.Kind = "HTTP 请求失败"
			retryable = res.StatusCode == 429 || res.StatusCode >= 500
		case strings.TrimSpace(string(body)) == "":
			responseErr.Kind = "空响应"
			retryable = true
		case card && !strings.Contains(string(body), "AttachmentSetting") && !strings.Contains(string(body), "blankTips") && !strings.Contains(string(body), "人脸识别") && !strings.Contains(string(body), "tipInfo"):
			responseErr.Kind = "章节卡片响应异常：缺少 AttachmentSetting"
		default:
			utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
			return string(body), nil
		}
		lastErr = responseErr
		if !retryable {
			return string(body), lastErr
		}
	}
	if lastErr == nil {
		lastErr = errors.New(operation + ": 重试次数无效")
	}
	return "", lastErr
}
