package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

const maxCourseListResponseBytes = 8 << 20

var courseListEndpoint = "https://mooc1-api.chaoxing.com/mycourse/backclazzdata"

func (cache *Session) FetchCourseListContext(ctx context.Context, retry int, lastErr error) (string, error) {
	if retry < 0 {
		return "", lastErr
	}
	method := "GET"

	client := cache.requestClient()
	req, err := http.NewRequestWithContext(ctx, method, courseListEndpoint, nil)

	if err != nil {
		return "", err
	}
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	req.Header.Add("User-Agent", GetUA("mobile"))
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxCourseListResponseBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxCourseListResponseBytes {
		return "", errors.New("课程列表响应过大")
	}
	if strings.Contains(string(body), "很抱歉，您所浏览的页面不存在") {
		lastErr = &RemoteError{Operation: "拉取课程列表", StatusCode: res.StatusCode, BodySummary: responseSummary(body)}
		return cache.FetchCourseListContext(ctx, retry-1, lastErr)
	}
	if err := validateResponse("拉取课程列表", res, body); err != nil {
		return "", err
	}
	return string(body), nil
}

func (cache *Session) FetchCourseStatusContext(ctx context.Context, courseListData string, retry int, lastErr error) (string, error) {
	if retry < 0 {
		return "", lastErr
	}
	urlStr := "https://mooc2-ans.chaoxing.com/mooc2-ans/mycourse/stu-job-info?clazzPersonStr=" + url.QueryEscape(courseListData)
	method := "GET"
	client := cache.requestClient()
	req, err := http.NewRequestWithContext(ctx, method, urlStr, nil)

	if err != nil {
		return "", err
	}
	req.Header.Add("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Add("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8,en-GB;q=0.7,en-US;q=0.6")
	req.Header.Add("Cache-Control", "no-cache")
	req.Header.Add("Connection", "keep-alive")
	req.Header.Add("Pragma", "no-cache")
	req.Header.Add("Sec-Fetch-Dest", "empty")
	req.Header.Add("Sec-Fetch-Mode", "cors")
	req.Header.Add("Sec-Fetch-Site", "same-origin")
	req.Header.Add("User-Agent", "Mozilla/5.0 (Linux; Android 11; MI10 Build/OPM1.171019.019; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/71.0.3578.99 Mobile Safari/537.36 (schild:5e5510ce86e012a7f489e7c488fc17b4) (device:MI10) Language/zh_CN com.chaoxing.mobile/ChaoXingStudy_3_6.6.4_android_phone_10831_263 (@Kalimdor)_c86f59bf72a9e4a0540b390d77d3ec3d Edg/142.0.0.0")
	req.Header.Add("X-Requested-With", "XMLHttpRequest")
	req.Header.Add("sec-ch-ua", "\"\"")
	req.Header.Add("sec-ch-ua-mobile", "?1")
	req.Header.Add("sec-ch-ua-platform", "\"\"")
	req.Header.Add("Host", "mooc2-ans.chaoxing.com")
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}

	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	if err := validateResponse("拉取课程完成状态", res, body); err != nil {
		return "", err
	}
	return string(body), nil
}
