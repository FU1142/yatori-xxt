package activity

import (
	"encoding/json"
	"errors"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"strings"
)

func submissionResponseBody(body string) string {
	if body == "" {
		return "未收到响应体"
	}
	return "响应体: " + body
}

func remoteTaskWriteStatusConfirmed(status string) bool {
	switch coursepkg.Normalize(status) {
	case "已交", "已完成", "已批阅":
		return true
	default:
		return false
	}
}

func shouldSubmitAnsweredQuestion(autoSubmit int) bool {
	return autoSubmit == 1
}

func submitActionName(kind string, submit bool) string {
	if submit {
		return kind + "提交"
	}
	return kind + "保存"
}

func summarizeRemoteResponse(responseBody string, err error) string {
	if err != nil {
		return err.Error()
	}
	var fields map[string]any
	if json.Unmarshal([]byte(responseBody), &fields) != nil {
		if strings.TrimSpace(responseBody) == "" {
			return "空响应"
		}
		return "非 JSON 响应"
	}
	if message, ok := stringField(fields, "msg", "message", "errorMsg", "error", "result"); ok {
		return message
	}
	if status, ok := boolField(fields, "status", "success", "isPassed", "result"); ok {
		if status {
			return "成功"
		}
		return "失败"
	}
	if code, ok := scalarField(fields, "code", "statusCode", "errorCode"); ok {
		return fmt.Sprintf("响应码 %v", code)
	}
	return "已收到响应"
}

type mediaProgressResponse struct {
	IsPassed   *bool  `json:"isPassed"`
	OutTimeMsg string `json:"OutTimeMsg"`
}

type taskStatusResponse struct {
	Status *bool `json:"status"`
}

func requireSuccessfulSubmitReport(responseBody string, action string, allowMessageSuccess ...bool) error {
	success, err := decodeSubmitSuccess(responseBody, allowMessageSuccess...)
	if err != nil {
		return fmt.Errorf("%s响应异常: %w", action, err)
	}
	if !success {
		return fmt.Errorf("%s失败: %s", action, summarizeRemoteResponse(responseBody, nil))
	}
	return nil
}

func decodeSubmitSuccess(responseBody string, allowMessageSuccess ...bool) (bool, error) {
	if strings.TrimSpace(responseBody) == "" {
		return false, errors.New("空响应")
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(responseBody), &fields); err != nil {
		return false, errors.New("非 JSON 响应")
	}
	if status, ok := boolField(fields, "status", "success", "isPassed", "result"); ok {
		return status, nil
	}
	if len(allowMessageSuccess) > 0 && allowMessageSuccess[0] {
		if message, ok := stringField(fields, "msg", "message", "result"); ok && isSubmitSuccessMessage(message) {
			return true, nil
		}
	}
	return false, errors.New("缺少成功状态")
}

func isSubmitSuccessMessage(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	return message == "success" ||
		message == "success!" ||
		strings.Contains(message, "保存成功") ||
		strings.Contains(message, "提交成功")
}

func summarizeStatusResponse(responseBody string, err error, status *bool) string {
	if err != nil {
		return "响应解析失败"
	}
	if status == nil {
		return summarizeRemoteResponse(responseBody, nil) + "，缺少 status"
	}
	if *status {
		return "成功"
	}
	return summarizeRemoteResponse(responseBody, nil)
}

func stringField(fields map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		value, ok := fields[key]
		if !ok {
			continue
		}
		body, ok := value.(string)
		if ok && strings.TrimSpace(body) != "" {
			return strings.TrimSpace(body), true
		}
	}
	return "", false
}

func boolField(fields map[string]any, keys ...string) (bool, bool) {
	for _, key := range keys {
		value, ok := fields[key]
		if !ok {
			continue
		}
		boolean, ok := value.(bool)
		if ok {
			return boolean, true
		}
	}
	return false, false
}

func scalarField(fields map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		value, ok := fields[key]
		if !ok {
			continue
		}
		switch value.(type) {
		case string, float64, bool:
			return value, true
		}
	}
	return nil, false
}

func decodeMediaProgressResponse(body string) (mediaProgressResponse, error) {
	var fields mediaProgressResponse
	err := json.Unmarshal([]byte(body), &fields)
	return fields, err
}

func decodeTaskStatusResponse(body string) (taskStatusResponse, error) {
	var fields taskStatusResponse
	err := json.Unmarshal([]byte(body), &fields)
	return fields, err
}
