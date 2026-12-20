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

	"github.com/yatori-dev/yatori-xxt/internal/config"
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
	Data       json.RawMessage
	Type       string
	Raw        string
	StatusCode int
	Attempts   int
	Endpoint   string
	Trace      []Attempt
}

type Attempt struct {
	Endpoint     string
	Number       int
	StatusCode   int
	ResponseBody string
	Error        string
}

type response struct {
	Code    *int            `json:"code"`
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
	Type    string          `json:"type"`
	Msg     json.RawMessage `json:"msg"`
	Message string          `json:"message"`
}

func Search(ctx context.Context, cfg config.QuestionBankConfig, question Question) (Result, error) {
	if len(cfg.Endpoints) == 0 {
		return Result{}, errors.New("题库未配置 endpoints")
	}
	timeout := cfg.TimeoutSeconds
	if timeout <= 0 {
		timeout = 30
	}
	return searchEndpoints(ctx, newClient(time.Duration(timeout)*time.Second), cfg.Endpoints, cfg, question)
}

func newClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("题库拒绝跟随重定向")
		},
	}
}

func search(ctx context.Context, client *http.Client, endpoint string, cfg config.QuestionBankConfig, question Question) (Result, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return Result{}, errors.New("题库 API Key 为空")
	}
	form, err := encodeForm(cfg.APIKey, question)
	if err != nil {
		return Result{}, err
	}
	return searchEndpointsWithForm(ctx, client, []string{endpoint}, cfg, form)
}

func searchEndpoints(ctx context.Context, client *http.Client, endpoints []string, cfg config.QuestionBankConfig, question Question) (Result, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return Result{}, errors.New("题库 API Key 为空")
	}
	form, err := encodeForm(cfg.APIKey, question)
	if err != nil {
		return Result{}, err
	}
	return searchEndpointsWithForm(ctx, client, endpoints, cfg, form)
}

func searchEndpointsWithForm(ctx context.Context, client *http.Client, endpoints []string, cfg config.QuestionBankConfig, form url.Values) (Result, error) {
	if len(endpoints) == 0 {
		return Result{}, errors.New("题库没有可用接口")
	}
	var lastResult Result
	var lastErr error
	attempts := 0
	var trace []Attempt
	for _, endpoint := range endpoints {
		result, err, retryEndpoint := searchEndpoint(ctx, client, endpoint, cfg, form, &attempts)
		trace = append(trace, result.Trace...)
		result.Trace = trace
		lastResult, lastErr = result, err
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if !retryEndpoint {
			return result, err
		}
	}
	return lastResult, lastErr
}

func searchEndpoint(ctx context.Context, client *http.Client, endpoint string, cfg config.QuestionBankConfig, form url.Values, attempts *int) (Result, error, bool) {
	var lastResult Result
	var lastErr error
	var traceRows []Attempt
	for attempt := 0; attempt <= cfg.EffectiveRetryCount(); attempt++ {
		if err := ctx.Err(); err != nil {
			return lastResult, err, false
		}
		result := Result{Attempts: *attempts, Endpoint: endpoint}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			trace := Attempt{Endpoint: endpoint, Number: *attempts + 1, Error: err.Error()}
			result.Trace = []Attempt{trace}
			return result, err, true
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		(*attempts)++
		result.Attempts = *attempts
		trace := Attempt{Endpoint: endpoint, Number: *attempts}
		resp, err := client.Do(req)
		if err != nil {
			lastResult, lastErr = result, fmt.Errorf("题库请求失败: %w", err)
			trace.Error = lastErr.Error()
		} else {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			result.Raw, result.StatusCode = string(body), resp.StatusCode
			trace.StatusCode, trace.ResponseBody = resp.StatusCode, string(body)
			if readErr != nil {
				lastResult, lastErr = result, fmt.Errorf("读取题库响应失败: %w", readErr)
				trace.Error = lastErr.Error()
			} else {
				var payload response
				if err := json.Unmarshal(body, &payload); err != nil {
					lastErr = fmt.Errorf("解析题库响应失败: %w", err)
					trace.Error = lastErr.Error()
					result.Trace = append(traceRows, trace)
					return result, lastErr, true
				}
				if payload.Code != nil && *payload.Code == 400 {
					lastErr = fmt.Errorf("题库 API Key 或请求无效: %s", responseMessage(payload))
					trace.Error = lastErr.Error()
					result.Trace = append(traceRows, trace)
					return result, lastErr, false
				}
				if payload.Code != nil && *payload.Code == 1 && hasAnswerData(payload.Data) {
					result.Data, result.Type = payload.Data, payload.Type
					result.Trace = append(traceRows, trace)
					return result, nil, false
				}
				lastErr = fmt.Errorf("题库查询失败: %s", responseMessage(payload))
				trace.Error = lastErr.Error()
				result.Trace = append(traceRows, trace)
				return result, lastErr, true
			}
		}
		traceRows = append(traceRows, trace)
		result.Trace = traceRows
		lastResult = result
		if attempt < cfg.EffectiveRetryCount() {
			select {
			case <-ctx.Done():
				return lastResult, ctx.Err(), false
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return lastResult, lastErr, true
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

func hasAnswerData(data json.RawMessage) bool {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return false
	}
	return strings.TrimSpace(text) != ""
}

func encodeForm(key string, question Question) (url.Values, error) {
	if question.Type < 0 || int(question.Type) >= len(qcore.QTypeStr) {
		return nil, errors.New("题库不支持未知题型")
	}
	if strings.TrimSpace(question.Content) == "" {
		return nil, errors.New("题库题干为空")
	}
	form := url.Values{"question": {question.Content}, "key": {key}, "type": {question.Type.String()}}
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
