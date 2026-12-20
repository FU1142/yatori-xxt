package question

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

type ResponsesProvider struct {
	Name           string
	BaseURL        string
	APIKey         string
	Model          string
	TimeoutSeconds int
	RetryCount     int
}

type ResponsesAttempt struct {
	Provider           string
	Protocol           string
	Endpoint           string
	Number             int
	StatusCode         int
	ResponseBody       string
	ParseLimitExceeded bool
	Error              string
}

type ResponsesAttemptObserver func(ResponsesAttempt)

var responsesCursor atomic.Uint64

type responsesRequest struct {
	Model string    `json:"model"`
	Input []Message `json:"input"`
}

type chatCompletionsRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type responsesResult struct {
	OutputText string `json:"output_text"`
	Output     []struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
}

type chatCompletionsResult struct {
	Choices []struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func NormalizeResponsesURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", errors.New("必须是包含 http:// 或 https:// 的 URL")
	}
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(path, "/responses"):
		parsed.Path = path
	case strings.HasSuffix(path, "/openai"):
		parsed.Path = path + "/responses"
	case strings.HasSuffix(path, "/v1"):
		parsed.Path = path + "/responses"
	default:
		parsed.Path = path + "/v1/responses"
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func ChatWithResponsesPoolObserved(ctx context.Context, providers []ResponsesProvider, messages AIChatMessages, validate func(string) error, observe ResponsesAttemptObserver) (string, error) {
	active := make([]ResponsesProvider, 0, len(providers))
	for _, provider := range providers {
		if strings.TrimSpace(provider.BaseURL) == "" || strings.TrimSpace(provider.APIKey) == "" || strings.TrimSpace(provider.Model) == "" {
			continue
		}
		active = append(active, provider)
	}
	if len(active) == 0 {
		return "", errors.New("没有可用的外部 AI")
	}
	start := int(responsesCursor.Add(1)-1) % len(active)
	errs := make([]error, 0, len(active))
	for offset := range active {
		provider := active[(start+offset)%len(active)]
		content, err := chatWithAutoProtocolObserved(ctx, provider, messages, validate, observe)
		if err == nil {
			return content, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", provider.Name, err))
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", errors.Join(errs...)
}

func chatWithProtocolObserved(ctx context.Context, provider ResponsesProvider, protocol string, messages AIChatMessages, validate func(string) error, observe ResponsesAttemptObserver) (string, error) {
	if protocol != "responses" && protocol != "chat_completions" {
		return "", fmt.Errorf("不支持的 AI 协议: %s", protocol)
	}
	endpoint, err := NormalizeAIURL(provider.BaseURL, protocol)
	if err != nil {
		return "", err
	}
	timeout := time.Duration(provider.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	var payload any = responsesRequest{Model: provider.Model, Input: messages.Messages}
	if protocol == "chat_completions" {
		payload = chatCompletionsRequest{Model: provider.Model, Messages: messages.Messages}
	}
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("编码 AI 请求失败: %w", err)
	}
	client := &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: timeout}
	attempts := provider.RetryCount + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+provider.APIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		trace := ResponsesAttempt{Provider: provider.Name, Protocol: protocol, Endpoint: endpoint, Number: attempt + 1}
		if err != nil {
			lastErr = fmt.Errorf("执行请求失败: %w", err)
			trace.Error = lastErr.Error()
		} else {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			trace.StatusCode, trace.ResponseBody = resp.StatusCode, string(body)
			if len(body) > 4<<20 {
				trace.ParseLimitExceeded = true
				body = body[:4<<20]
			}
			if readErr != nil {
				lastErr = fmt.Errorf("读取响应失败: %w", readErr)
				trace.Error = lastErr.Error()
			} else if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
				lastErr = &aiHTTPError{status: resp.StatusCode, body: string(body)}
				trace.Error = lastErr.Error()
				if unsupportedAIProtocol(lastErr) {
					if observe != nil {
						observe(trace)
					}
					return "", lastErr
				}
			} else {
				content, parseErr := parseAIContent(body, protocol)
				if parseErr == nil && validate != nil {
					parseErr = validate(content)
				}
				if parseErr == nil {
					if observe != nil {
						observe(trace)
					}
					return content, nil
				}
				lastErr = parseErr
				trace.Error = lastErr.Error()
			}
		}
		if observe != nil {
			observe(trace)
		}
		if attempt+1 < attempts {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return "", lastErr
}

func NormalizeAIURL(value, protocol string) (string, error) {
	if protocol == "auto" || protocol == "" {
		protocol = preferredAIProtocol(value)
	}
	if protocol == "chat_completions" {
		return NormalizeChatCompletionsURL(value)
	}
	return NormalizeResponsesURL(value)
}

func NormalizeChatCompletionsURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", errors.New("必须是包含 http:// 或 https:// 的 URL")
	}
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		parsed.Path = path
	case strings.HasSuffix(path, "/v1"):
		parsed.Path = path + "/chat/completions"
	case strings.HasSuffix(path, "/openai"):
		parsed.Path = path + "/v1/chat/completions"
	default:
		parsed.Path = path + "/v1/chat/completions"
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func parseAIContent(body []byte, protocol string) (string, error) {
	if protocol == "responses" {
		return parseResponsesContent(body)
	}
	var response chatCompletionsResult
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("解析 Chat Completions 响应失败: %w；响应体: %s", err, strings.TrimSpace(string(body)))
	}
	if len(response.Choices) == 0 || len(response.Choices[0].Message.Content) == 0 {
		return "", fmt.Errorf("Chat Completions 回复为空；响应体: %s", strings.TrimSpace(string(body)))
	}
	var text string
	if err := json.Unmarshal(response.Choices[0].Message.Content, &text); err == nil {
		if text = strings.TrimSpace(text); text != "" {
			return text, nil
		}
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(response.Choices[0].Message.Content, &parts); err == nil {
		var texts []string
		for _, part := range parts {
			if value := strings.TrimSpace(part.Text); value != "" {
				texts = append(texts, value)
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "\n"), nil
		}
	}
	return "", fmt.Errorf("Chat Completions 回复为空；响应体: %s", strings.TrimSpace(string(body)))
}

func parseResponsesContent(body []byte) (string, error) {
	var response responsesResult
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("解析 Responses 响应失败: %w；响应体: %s", err, strings.TrimSpace(string(body)))
	}
	if content := strings.TrimSpace(response.OutputText); content != "" {
		return content, nil
	}
	var parts []string
	for _, output := range response.Output {
		for _, item := range output.Content {
			if text := strings.TrimSpace(item.Text); text != "" {
				parts = append(parts, text)
			}
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("Responses 回复为空；响应体: %s", strings.TrimSpace(string(body)))
	}
	return strings.Join(parts, "\n"), nil
}
