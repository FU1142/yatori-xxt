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
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
)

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

func NormalizeAIURL(value, protocol string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("无效的 AI 地址")
	}
	var suffix string
	switch protocol {
	case config.ChatCompletions:
		suffix = "/chat/completions"
	case config.Responses:
		suffix = "/responses"
	default:
		return "", errors.New("未知的 AI 协议")
	}
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		path = strings.TrimSuffix(path, "/chat/completions")
	case strings.HasSuffix(path, "/responses"):
		path = strings.TrimSuffix(path, "/responses")
	case strings.HasSuffix(path, "/v1"), protocol == config.Responses && strings.HasSuffix(path, "/openai"):
	default:
		path += "/v1"
	}
	parsed.Path = path + suffix
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func Chat(ctx context.Context, cfg config.AppConfig, messages AIChatMessages) (string, error) {
	endpoint, err := NormalizeAIURL(cfg.AIBaseURL, cfg.AIProtocol)
	if err != nil {
		return "", err
	}
	var payload any = responsesRequest{Model: cfg.AIModel, Input: messages.Messages}
	if cfg.AIProtocol == config.ChatCompletions {
		payload = chatCompletionsRequest{Model: cfg.AIModel, Messages: messages.Messages}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("编码 AI 请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	if cfg.AIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.AIKey)
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("AI 请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI 请求失败: HTTP %d", resp.StatusCode)
	}
	const limit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", fmt.Errorf("读取 AI 响应失败: %w", err)
	}
	if len(raw) > limit {
		return "", errors.New("AI 响应超过 4 MiB")
	}
	return parseAIContent(raw, cfg.AIProtocol)
}

func parseAIContent(body []byte, protocol string) (string, error) {
	if protocol == config.Responses {
		return parseResponsesContent(body)
	}
	var response chatCompletionsResult
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("解析 Chat Completions 响应失败: %w", err)
	}
	if len(response.Choices) == 0 || len(response.Choices[0].Message.Content) == 0 {
		return "", errors.New("Chat Completions 回复为空")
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
	return "", errors.New("Chat Completions 回复为空")
}

func parseResponsesContent(body []byte) (string, error) {
	var response responsesResult
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("解析 Responses 响应失败: %w", err)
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
		return "", errors.New("Responses 回复为空")
	}
	return strings.Join(parts, "\n"), nil
}
