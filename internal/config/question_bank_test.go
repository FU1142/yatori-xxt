package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestQuestionBankDefaultsValidationAndExplicitZeroRetry(t *testing.T) {
	cfg := defaultQuestionBankConfig()
	if cfg.TimeoutSeconds != 30 || cfg.EffectiveRetryCount() != 1 {
		t.Fatalf("defaults = %#v", cfg)
	}
	if err := validateQuestionBankConfig(cfg); err != nil {
		t.Fatalf("unconfigured question bank rejected: %v", err)
	}
	cfg.APIKey = "  test-key  "
	zero := 0
	cfg.RetryCount = &zero
	if err := validateQuestionBankConfig(cfg); err != nil {
		t.Fatalf("explicit retry_count=0 rejected: %v", err)
	}
	normalizeQuestionBankConfig(&cfg)
	if cfg.APIKey != "test-key" || cfg.EffectiveRetryCount() != 0 {
		t.Fatalf("normalized config = %#v", cfg)
	}

	for _, invalid := range []QuestionBankConfig{
		{APIKey: "key", TimeoutSeconds: 121, RetryCount: &zero},
		{APIKey: "key", TimeoutSeconds: 30, RetryCount: func() *int { n := -1; return &n }()},
		{APIKey: "key", TimeoutSeconds: 30, RetryCount: func() *int { n := 4; return &n }()},
	} {
		if err := validateQuestionBankConfig(invalid); err == nil {
			t.Fatalf("invalid config accepted: %#v", invalid)
		}
	}
}

func TestQuestionBankLegacySwitchIsIgnoredAndRemovedOnSave(t *testing.T) {
	for _, legacy := range []string{"enabled = false", "enabled = true", ""} {
		t.Run(legacy, func(t *testing.T) {
			path := tempConfigPath(t)
			writeConfig(t, path, "[question_bank]\n"+legacy+"\napi_key = '  bank-key  '\ntimeout_seconds = 45\nretry_count = 0\n")
			cfg, err := loadAppConfigFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.QuestionBank.APIKey != "bank-key" || cfg.QuestionBank.TimeoutSeconds != 45 || cfg.QuestionBank.EffectiveRetryCount() != 0 {
				t.Fatalf("legacy config lost credentials or overrides: %#v", cfg.QuestionBank)
			}
			store := newAppConfigStoreWithPath(cfg, path)
			if err := store.Persist(cfg); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]any
			if err := toml.Unmarshal(data, &values); err != nil {
				t.Fatal(err)
			}
			if _, exists := values["question_bank"].(map[string]any)["enabled"]; exists {
				t.Fatal("legacy question bank switch persisted to TOML")
			}
			body, err := json.Marshal(cfg.QuestionBank)
			if err != nil || strings.Contains(string(body), "enabled") {
				t.Fatalf("legacy switch exposed in JSON: %s, err=%v", body, err)
			}
			saved, err := store.Saved()
			if err != nil || saved.QuestionBank.APIKey != "bank-key" || saved.QuestionBank.EffectiveRetryCount() != 0 {
				t.Fatalf("saved bank config = %#v, err=%v", saved.QuestionBank, err)
			}
		})
	}
}
