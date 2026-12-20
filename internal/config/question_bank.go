package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

type QuestionBankConfig struct {
	Endpoints      []string `mapstructure:"endpoints" json:"endpoints" toml:"endpoints"`
	APIKey         string   `mapstructure:"api_key" json:"apiKey" toml:"api_key"`
	TimeoutSeconds int      `mapstructure:"timeout_seconds" json:"timeoutSeconds" toml:"timeout_seconds"`
	RetryCount     *int     `mapstructure:"retry_count" json:"retryCount" toml:"retry_count"`
}

func (cfg QuestionBankConfig) EffectiveRetryCount() int {
	if cfg.RetryCount == nil {
		return 1
	}
	return *cfg.RetryCount
}

func defaultQuestionBankConfig() QuestionBankConfig {
	retries := 1
	return QuestionBankConfig{Endpoints: []string{}, TimeoutSeconds: 30, RetryCount: &retries}
}

func normalizeQuestionBankConfig(cfg *QuestionBankConfig) {
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	endpoints := make([]string, 0, len(cfg.Endpoints))
	for _, ep := range cfg.Endpoints {
		if trimmed := strings.TrimSpace(ep); trimmed != "" {
			endpoints = append(endpoints, trimmed)
		}
	}
	cfg.Endpoints = endpoints
	if cfg.TimeoutSeconds == 0 {
		cfg.TimeoutSeconds = 30
	}
	if cfg.RetryCount == nil {
		retries := 1
		cfg.RetryCount = &retries
	}
}

func validateQuestionBankConfig(cfg QuestionBankConfig) error {
	for i, ep := range cfg.Endpoints {
		parsed, err := url.Parse(ep)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("question_bank.endpoints[%d] 必须是包含 http:// 或 https:// 的有效 URL", i)
		}
	}
	if cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds > 120 {
		return errors.New("question_bank.timeout_seconds 必须在 1 到 120 之间")
	}
	if retries := cfg.EffectiveRetryCount(); retries < 0 || retries > 3 {
		return errors.New("question_bank.retry_count 必须在 0 到 3 之间")
	}
	return nil
}
