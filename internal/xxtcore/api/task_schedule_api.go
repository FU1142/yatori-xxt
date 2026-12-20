package api

import (
	"context"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxTaskScheduleHTMLSize = 2 << 20

func resolveTaskDotaskURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("解析 dotaskurl 失败: %w", err)
	}
	if !parsed.IsAbs() {
		parsed = (&url.URL{Scheme: "https", Host: "mooc1-api.chaoxing.com"}).ResolveReference(parsed)
	}
	if !isChaoxingHTTPSURL(parsed) {
		return nil, errors.New("dotaskurl 不是受支持的学习通 HTTPS 地址")
	}
	return parsed, nil
}

func isChaoxingHTTPSURL(parsed *url.URL) bool {
	if parsed == nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "chaoxing.com" || strings.HasSuffix(host, ".chaoxing.com")
}

func (cache *Session) FetchTaskPageHTMLContext(ctx context.Context, taskType, rawURL string) (string, string, error) {
	target, err := resolveTaskDotaskURL(rawURL)
	if err != nil {
		return "", "", err
	}
	client := *cache.requestClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("任务页面重定向次数过多")
		}
		if !isChaoxingHTTPSURL(req.URL) {
			return errors.New("任务页面重定向到非学习通 HTTPS 地址")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", "", err
	}
	userAgent := GetUA("mobile")
	if taskType == "exam" {
		userAgent = cache.examUserAgent()
	} else if taskType != "work" {
		return "", "", fmt.Errorf("不支持的任务类型: %s", taskType)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("X-Requested-With", "com.chaoxing.mobile")
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return "", "", fmt.Errorf("任务页面返回 HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxTaskScheduleHTMLSize+1))
	if err != nil {
		return "", "", err
	}
	if len(body) > maxTaskScheduleHTMLSize {
		return "", "", errors.New("任务页面响应过大")
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	finalURL := target.String()
	if res.Request != nil && res.Request.URL != nil {
		finalURL = res.Request.URL.String()
	}
	return string(body), finalURL, nil
}

func (cache *Session) FetchTaskScheduleHTMLContext(ctx context.Context, taskType, taskRefID, msgID, courseID, userID, classID, encTask string) (string, error) {
	path := "/android/mtaskmsgspecial"
	userAgent := GetUA("mobile")
	if taskType == "exam" {
		path = "/exam-ans/android/mtaskmsgspecial"
		userAgent = cache.examUserAgent()
	} else if taskType != "work" {
		return "", fmt.Errorf("不支持的任务类型: %s", taskType)
	}
	query := url.Values{
		"taskrefId": {taskRefID}, "msgId": {msgID}, "courseId": {courseID},
		"userId": {userID}, "clazzId": {classID}, "type": {taskType}, "enc_task": {encTask},
	}
	client := *cache.requestClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("太多重定向")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com"+path+"?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh_CN")
	req.Header.Set("X-Requested-With", "com.chaoxing.mobile")
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("任务时间页面返回 HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxTaskScheduleHTMLSize+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxTaskScheduleHTMLSize {
		return "", errors.New("任务时间页面响应过大")
	}
	return string(body), nil
}
