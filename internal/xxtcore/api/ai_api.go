package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

var (
	studentNameRegex = regexp.MustCompile(`"studentName"\s*:\s*"([^"]+)"`)
	courseLocks      sync.Map
)

func (cache *Session) AnswerWithAI(classId, courseId, cpi string, aiChatMessages question.AIChatMessages) (string, error) {
	return cache.AnswerWithAIContext(context.Background(), classId, courseId, cpi, aiChatMessages)
}

func (cache *Session) AnswerWithAIContext(ctx context.Context, classId, courseId, cpi string, aiChatMessages question.AIChatMessages) (string, error) {
	unlock, err := lockAICourse(ctx, courseId)
	if err != nil {
		return "", err
	}
	defer unlock()
	informHtml, err := cache.xxtAiInformAPIContext(ctx, classId, courseId, cpi, 1, nil)
	if err != nil {
		return "", fmt.Errorf("拉取学习通 AI 参数失败: %w", err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(informHtml))
	if err != nil {
		return "", fmt.Errorf("解析学习通 AI 参数失败: %w", err)
	}
	get := func(id string) string { v, _ := doc.Find("#" + id).Attr("value"); return v }
	var messages []string
	for _, msg := range aiChatMessages.Messages {
		messages = append(messages, msg.Content)
	}
	studentName := ""
	if match := studentNameRegex.FindStringSubmatch(informHtml); len(match) > 1 {
		studentName = match[1]
	}
	required := map[string]string{
		"cozeEnc": get("cozeEnc"), "userId": get("userId"), "courseId": get("courseId"),
		"clazzId": get("clazzId"), "conversationId": get("conversationId"), "personId": get("personId"),
	}
	resolvedCourseID, err := resolveAICourseID(required["courseId"], courseId)
	if err != nil {
		return "", err
	}
	required["courseId"] = resolvedCourseID
	for name, value := range required {
		if strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("学习通 AI 参数缺少 %s", name)
		}
	}
	return cache.xxtAiAnswerAPIContext(ctx, required["cozeEnc"], required["userId"], required["courseId"], required["clazzId"], required["conversationId"], get("courseName"), studentName, required["personId"], strings.Join(messages, "\n\n"), 1, nil)
}

func resolveAICourseID(pageCourseID, requestCourseID string) (string, error) {
	pageCourseID, requestCourseID = strings.TrimSpace(pageCourseID), strings.TrimSpace(requestCourseID)
	if pageCourseID == "" {
		return requestCourseID, nil
	}
	if requestCourseID != "" && pageCourseID != requestCourseID {
		return "", fmt.Errorf("学习通 AI 参数 courseId 不一致: 页面=%s 请求=%s", pageCourseID, requestCourseID)
	}
	return pageCourseID, nil
}

func lockAICourse(ctx context.Context, courseID string) (func(), error) {
	semaphore, _ := courseLocks.LoadOrStore(courseID, make(chan struct{}, 1))
	ch := semaphore.(chan struct{})
	select {
	case ch <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-ch
			return nil, err
		}
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (cache *Session) xxtAiInformAPIContext(ctx context.Context, clazzId, courseId, cpi string, retry int, lastErr error) (string, error) {
	for {
		if retry < 0 {
			return "", lastErr
		}
		urlStr := "https://stat2-ans.chaoxing.com/bot/index?fromWorkbench=true&upload=true&clazzid=" + clazzId + "&showToolbox=false&bgColorNone=true&app_id=1192651262850&courseid=" + courseId + "&cpi=" + cpi + "&bot_id=7438777570621653018&ut=s"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
		if err != nil {
			return "", err
		}
		addHeaders(req, map[string]string{
			"User-Agent": utils.DefaultUserAgent, "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
			"Cache-Control": "max-age=0", "sec-ch-ua": `"Microsoft Edge";v="143", "Chromium";v="143", "Not A(Brand";v="24"`,
			"sec-ch-ua-mobile": "?0", "sec-ch-ua-platform": `"Windows"`, "Upgrade-Insecure-Requests": "1",
			"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-User": "?1", "Sec-Fetch-Dest": "document",
			"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8,en-GB;q=0.7,en-US;q=0.6", "Host": "stat2-ans.chaoxing.com", "Connection": "keep-alive",
		})
		addCookies(req, cache.cookies)
		res, err := cache.requestClient().Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			retry, lastErr = retry-1, err
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return string(body), fmt.Errorf("读取学习通 AI 参数响应失败: %w; 响应体: %s", err, body)
		}
		if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
			return "", fmt.Errorf("学习通 AI 参数接口返回 HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return "", errors.New("学习通 AI 参数接口返回空响应")
		}
		return string(body), nil
	}
}

func (cache *Session) xxtAiAnswerAPIContext(ctx context.Context, cozeEnc, userId, courseId, classId, conversationId, courseName, studentName, personId, content string, retry int, lastErr error) (string, error) {
	if retry < 0 {
		return "", lastErr
	}
	urlStr := "https://stat2-ans.chaoxing.com/stat2/bot/talk-v1?cozeEnc=" + cozeEnc + "&botId=7438777570621653018&userId=" + userId + "&appId=1192651262850&courseid=" + courseId + "&clazzid=" + classId + "&ut=s"
	payload := []map[string]any{{
		"role": "user", "content": content,
		"baseData": map[string]any{
			"conversationId": conversationId, "userId": userId, "appId": "1192651262850",
			"botId": "7438777570621653018", "custom_variables": map[string]string{
				"courseName": courseName, "studentName": studentName, "weakKnowledgePoint": "{}",
			}, "shortcut_command": map[string]any{}, "sourceInfo": "", "sdkFlag": "false",
			"courseid": courseId, "clazzid": classId, "personid": personId,
		},
	}}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("编码学习通 AI 请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("创建学习通 AI 请求失败: %w", err)
	}
	addHeaders(req, map[string]string{
		"User-Agent": utils.DefaultUserAgent, "sec-ch-ua-platform": `"Windows"`,
		"sec-ch-ua": `"Microsoft Edge";v="143", "Chromium";v="143", "Not A(Brand";v="24"`, "sec-ch-ua-mobile": "?0",
		"Origin": "https://stat2-ans.chaoxing.com", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors",
		"Sec-Fetch-Dest": "empty", "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8,en-GB;q=0.7,en-US;q=0.6",
		"Content-Type": "application/json", "Accept": "*/*", "Host": "stat2-ans.chaoxing.com", "Connection": "keep-alive",
	})
	addCookies(req, cache.cookies)
	client := *cache.requestClient()
	client.Timeout = 2 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return cache.xxtAiAnswerAPIContext(ctx, cozeEnc, userId, courseId, classId, conversationId, courseName, studentName, personId, content, retry-1, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		responseBody, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return string(responseBody), fmt.Errorf("学习通 AI 接口返回 HTTP %d，读取响应失败: %w; 响应体: %s", resp.StatusCode, readErr, responseBody)
		}
		return string(responseBody), fmt.Errorf("学习通 AI 接口返回 HTTP %d: %s", resp.StatusCode, string(responseBody))
	}
	finalAnswer, streamErr := readAIStream(resp.Body)
	if streamErr != nil {
		if ctx.Err() != nil {
			return finalAnswer, ctx.Err()
		}
		if retry == 0 {
			return finalAnswer, streamErr
		}
		resp.Body.Close()
		return cache.xxtAiAnswerAPIContext(ctx, cozeEnc, userId, courseId, classId, conversationId, courseName, studentName, personId, content, retry-1, streamErr)
	}
	if _, err := decodeXXTAIAnswer(finalAnswer); err != nil {
		formatErr := fmt.Errorf("学习通 AI 回复格式错误: %w", err)
		if retry == 0 {
			return finalAnswer, formatErr
		}
		resp.Body.Close()
		content += "\n\n你刚才生成的回复无法解析为 JSON 字符串数组，请严格只输出例如 [\"答案\"]，不要输出解释。"
		corrected, correctionErr := cache.xxtAiAnswerAPIContext(ctx, cozeEnc, userId, courseId, classId, conversationId, courseName, studentName, personId, content, retry-1, formatErr)
		if correctionErr != nil {
			return corrected, fmt.Errorf("首次回复=%s；纠正回复=%s: %w", finalAnswer, corrected, correctionErr)
		}
		return corrected, nil
	}
	return finalAnswer, nil
}
