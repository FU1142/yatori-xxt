package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

func (cache *Session) sendChapterWorkSubmission(client *http.Client, req *http.Request) (string, error) {
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: 提交章节测试任务点请求失败: %w", ErrRemoteWriteOutcomeUnknown, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("%w: 读取章节测试任务点提交响应失败: %w", ErrRemoteWriteOutcomeUnknown, err)
	}
	utils.CookiesAddNoRepetition(&cache.cookies, resp.Cookies())
	if strings.Contains(string(body), "请输入验证码") || strings.Contains(string(body), "请输入图片中的验证码") {
		return string(body), ErrImageCaptchaRequired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return string(body), fmt.Errorf("%w: 作业提交 HTTP %d: %s", ErrRemoteWriteOutcomeUnknown, resp.StatusCode, body)
	}
	var result struct {
		Status *bool  `json:"status"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Status == nil {
		return string(body), fmt.Errorf("%w: 作业写响应格式无效: %s", ErrRemoteWriteOutcomeUnknown, body)
	}
	if !*result.Status {
		return string(body), fmt.Errorf("作业提交失败: %s", result.Msg)
	}
	return string(body), nil
}
