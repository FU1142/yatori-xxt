package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	MaxWorkerCount  = 32
	ChatCompletions = "chat_completions"
	Responses       = "responses"
)

type AppConfig struct {
	WorkerCount     int
	QuestionBankURL string
	AIBaseURL       string
	AIKey           string
	AIModel         string
	AIProtocol      string
}

func DefaultAppConfig() AppConfig {
	return AppConfig{WorkerCount: DefaultWorkerCount, AIProtocol: ChatCompletions}
}

func (cfg AppConfig) Validate() error {
	if cfg.WorkerCount < 1 || cfg.WorkerCount > MaxWorkerCount {
		return fmt.Errorf("并发数应为 1 到 %d", MaxWorkerCount)
	}
	if cfg.QuestionBankURL != "" && !validHTTPURL(cfg.QuestionBankURL) {
		return errors.New("题库地址必须是有效的 HTTP 或 HTTPS URL")
	}
	if cfg.AIProtocol != Responses && cfg.AIProtocol != ChatCompletions {
		return errors.New("AI 协议仅支持 Chat Completions 和 Responses")
	}
	if cfg.AIBaseURL == "" && cfg.AIModel == "" && cfg.AIKey == "" {
		return nil
	}
	if !validHTTPURL(cfg.AIBaseURL) {
		return errors.New("AI 地址必须是有效的 HTTP 或 HTTPS URL")
	}
	if strings.TrimSpace(cfg.AIModel) == "" {
		return errors.New("请填写 AI 模型")
	}
	if strings.ContainsAny(cfg.AIKey, "\r\n") {
		return errors.New("AI 密钥不能包含换行符")
	}
	return nil
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.Contains(u.Host, ",") || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || strings.ContainsAny(raw, " \t\n\r") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return !strings.HasSuffix(u.Host, ":")
}
