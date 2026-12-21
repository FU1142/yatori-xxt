package questionbank

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

type Option struct {
	Key  string
	Text string
}

type Question struct {
	Type          qcore.QType
	Content       string
	Options       []Option
	BlankCount    int
	MatchingItems []string
}

type Result struct {
	Data json.RawMessage
	Type string
}

type response struct {
	Code    int
	Data    json.RawMessage
	Type    string
	Msg     json.RawMessage
	Message string
}

func Search(ctx context.Context, endpoint string, question Question) (Result, error) {
	form, err := encodeForm(question)
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("题库请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("题库请求失败: HTTP %d", resp.StatusCode)
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return Result{}, fmt.Errorf("读取题库响应失败: %w", err)
	}
	if len(body) > limit {
		return Result{}, errors.New("题库响应超过 4 MiB")
	}
	var payload response
	if err := json.Unmarshal(body, &payload); err != nil {
		return Result{}, fmt.Errorf("解析题库响应失败: %w", err)
	}
	if payload.Code != 1 {
		return Result{}, fmt.Errorf("题库查询失败: %s", responseMessage(payload))
	}
	if len(payload.Data) == 0 || string(payload.Data) == "null" {
		return Result{}, errors.New("题库未返回答案")
	}
	return Result{Data: payload.Data, Type: payload.Type}, nil
}

func responseMessage(payload response) string {
	message := jsonMessageText(payload.Msg)
	if message == "" {
		message = strings.TrimSpace(payload.Message)
	} else if payload.Message != "" {
		message += " " + strings.TrimSpace(payload.Message)
	}
	if message == "" {
		return "无详细错误信息"
	}
	return message
}

func jsonMessageText(raw json.RawMessage) string {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text)
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	return ""
}

func encodeForm(question Question) (url.Values, error) {
	if question.Type < 0 || int(question.Type) >= len(qcore.QTypeStr) {
		return nil, errors.New("题库不支持未知题型")
	}
	if strings.TrimSpace(question.Content) == "" {
		return nil, errors.New("题库题干为空")
	}
	form := url.Values{"question": {question.Content}, "type": {question.Type.String()}}
	options := make([]string, 0, len(question.Options))
	for _, option := range question.Options {
		options = append(options, cleanOptionText(option.Text))
	}
	if question.Type == qcore.FillInTheBlank {
		if question.BlankCount < 1 {
			return nil, errors.New("填空题空数未知，跳过题库查询")
		}
		options = []string{strconv.Itoa(question.BlankCount)}
	} else if question.Type == qcore.ShortAnswer {
		options = []string{"1"}
	} else if question.Type == qcore.TrueOrFalse {
		options = []string{"对", "错"}
	}
	if len(options) > 0 {
		encoded, err := json.Marshal(options)
		if err != nil {
			return nil, err
		}
		form.Set("options", string(encoded))
	}
	return form, nil
}
