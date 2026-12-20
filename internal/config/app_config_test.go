package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestDefaultConfigTemplateUsesTypedDefaults(t *testing.T) {
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(strings.NewReader(defaultAppConfigTOML())); err != nil {
		t.Fatalf("parse default template: %v", err)
	}
	var got AppConfig
	if err := v.Unmarshal(&got); err != nil {
		t.Fatalf("decode default template: %v", err)
	}
	normalizeAppConfig(&got)
	want := defaultAppConfig()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("template defaults differ from typed defaults\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestTaskWorkerCountValidation(t *testing.T) {
	cfg := defaultAppConfig()
	if got := cfg.Task.EffectiveWorkerCount(); got != 3 {
		t.Fatalf("default worker count = %d, want 3", got)
	}
	cfg.Task.WorkerCount = 6
	normalizeAppConfig(&cfg)
	if err := validateAppConfig(cfg); err != nil {
		t.Fatalf("valid worker count rejected: %v", err)
	}
	cfg.Task.WorkerCount = -1
	normalizeAppConfig(&cfg)
	if err := validateAppConfig(cfg); err == nil {
		t.Fatal("negative worker count accepted")
	}
}

func TestAIProviderDefaultsAndValidation(t *testing.T) {
	cfg := defaultAppConfig()
	cfg.AI.Providers = []AIProviderConfig{{Enabled: true, Name: "  primary ", BaseURL: " https://example.com/v1/ ", APIKey: " key ", Model: " model "}}
	normalizeAppConfig(&cfg)
	if err := validateAppConfig(cfg); err != nil {
		t.Fatalf("validateAppConfig() error = %v", err)
	}
	normalizeAppConfig(&cfg)
	provider := cfg.AI.Providers[0]
	if provider.Name != "primary" || provider.BaseURL != "https://example.com/v1/" || provider.APIKey != "key" || provider.Model != "model" || provider.TimeoutSeconds != 60 || provider.EffectiveRetryCount() != 2 {
		t.Fatalf("provider normalization = %#v", provider)
	}
	for _, tc := range []struct {
		name     string
		provider AIProviderConfig
		field    string
	}{
		{"invalid URL", AIProviderConfig{Enabled: true, Name: "x", BaseURL: "not-url", APIKey: "key", Model: "m", TimeoutSeconds: 60}, "base_url"},
		{"invalid timeout", AIProviderConfig{Enabled: true, Name: "x", BaseURL: "https://example.com", APIKey: "key", Model: "m", TimeoutSeconds: 601}, "timeout_seconds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := cfg
			bad.AI.Providers = []AIProviderConfig{tc.provider}
			normalizeAppConfig(&bad)
			if err := validateAppConfig(bad); err == nil || !strings.Contains(err.Error(), "ai.providers[0]."+tc.field) {
				t.Fatalf("provider validation error = %v, want field %s", err, tc.field)
			}
		})
	}
}

func TestAIProviderChatCompletionsURLValidation(t *testing.T) {
	cfg := defaultAppConfig()
	cfg.AI.Providers = []AIProviderConfig{{Enabled: true, Name: "chat", BaseURL: "https://example.com/v1/chat/completions", APIKey: "key", Model: "model", TimeoutSeconds: 60}}
	normalizeAppConfig(&cfg)
	if err := validateAppConfig(cfg); err != nil {
		t.Fatalf("validateAppConfig() error = %v", err)
	}
	for input, want := range map[string]string{
		"https://example.com":                     "https://example.com/v1/chat/completions",
		"https://example.com/v1":                  "https://example.com/v1/chat/completions",
		"https://example.com/v1/chat/completions": "https://example.com/v1/chat/completions",
	} {
		got, err := question.NormalizeChatCompletionsURL(input)
		if err != nil || got != want {
			t.Errorf("normalizeChatCompletionsURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestAIProviderIgnoresLegacyProtocolAndOmitsItOnSave(t *testing.T) {
	for _, protocol := range []string{"responses", "chat_completions", "auto", "unknown"} {
		t.Run(protocol, func(t *testing.T) {
			v := viper.New()
			v.SetConfigType("toml")
			if err := v.ReadConfig(strings.NewReader(`
[[ai.providers]]
enabled = true
name = "legacy"
protocol = "` + protocol + `"
base_url = "https://example.com/v1/chat/completions"
api_key = "key"
model = "model"
`)); err != nil {
				t.Fatal(err)
			}
			var cfg AppConfig
			if err := v.Unmarshal(&cfg); err != nil {
				t.Fatal(err)
			}
			path := tempConfigPath(t)
			store := newAppConfigStoreWithPath(cfg, path)
			if err := store.Persist(cfg); err != nil {
				t.Fatal(err)
			}
			saved, err := store.Saved()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(saved.AI, store.Current().AI) {
				t.Fatal("saved and runtime providers differ")
			}
			got, err := question.NormalizeAIURL(saved.AI.Providers[0].BaseURL, "auto")
			if err != nil || got != "https://example.com/v1/chat/completions" {
				t.Fatalf("auto URL=%q err=%v", got, err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "protocol") {
				t.Fatal("legacy protocol persisted to TOML")
			}
			body, err := json.Marshal(saved.AI)
			if err != nil || strings.Contains(string(body), "protocol") {
				t.Fatalf("protocol exposed in config JSON: %s, err=%v", body, err)
			}
		})
	}
}

func TestNormalizeResponsesURL(t *testing.T) {
	for input, want := range map[string]string{
		"http://127.0.0.1:3001/openai":           "http://127.0.0.1:3001/openai/responses",
		"http://127.0.0.1:3001/openai/responses": "http://127.0.0.1:3001/openai/responses",
		"https://example.com/v1":                 "https://example.com/v1/responses",
	} {
		got, err := question.NormalizeResponsesURL(input)
		if err != nil || got != want {
			t.Errorf("normalizeResponsesURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestLoadAppConfigCreatesPrivateConfig(t *testing.T) {
	configPath := tempConfigPath(t)
	first, err := loadAppConfigFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadAppConfigFile(configPath)
	if err != nil || !reflect.DeepEqual(reloaded, first) {
		t.Fatalf("configuration changed on reload: %v", err)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("default config file was not created: %v", err)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat default config file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != 0600 {
			t.Fatalf("default config mode = %o, want 600", got)
		}
	}
}

func TestLoadAppConfigLoadsValues(t *testing.T) {
	configPath := tempConfigPath(t)
	writeConfig(t, configPath, `
[app]
version = "  2026.07.07  "

[database]
path = "yatori.db"

[log]
task_dir = "assets/log/tasks"
`)

	cfg, err := loadAppConfigFile(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.App.Version != "2026.07.07" {
		t.Fatalf("app version = %q, want trimmed value", cfg.App.Version)
	}
	if cfg.Database.Path != "yatori.db" {
		t.Fatalf("database path = %q, want yatori.db", cfg.Database.Path)
	}
}

func TestLoadAppConfigUsesEnvironmentPath(t *testing.T) {
	configPath := tempConfigPath(t)
	writeConfig(t, configPath, `
[app]
version = "env-version"
`)
	t.Setenv(appConfigEnv, configPath)

	cfg, err := LoadAppConfig()
	if err != nil {
		t.Fatalf("load config from environment path: %v", err)
	}
	if cfg.App.Version != "env-version" {
		t.Fatalf("version = %q, want environment config", cfg.App.Version)
	}
	store := NewAppConfigStore(cfg)
	if store.path() != configPath {
		t.Fatalf("store path = %q, want %q", store.path(), configPath)
	}
}

func TestLoadAppConfigEnvironmentPathMustExist(t *testing.T) {
	t.Setenv(appConfigEnv, filepath.Join(t.TempDir(), "missing.toml"))
	if _, err := LoadAppConfig(); err == nil {
		t.Fatal("expected missing environment config to fail")
	}
}

func TestLoadAppConfigNormalizesBlankValues(t *testing.T) {
	configPath := tempConfigPath(t)
	writeConfig(t, configPath, `
[database]
path = "  "

[log]
task_dir = "  "
`)

	cfg, err := loadAppConfigFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Path != "yatori.db" || cfg.Log.TaskDir != "assets/log/tasks" {
		t.Fatalf("blank values were not normalized: %#v", cfg)
	}
}

func TestLoadAppConfigReportsInvalidTOML(t *testing.T) {
	configPath := tempConfigPath(t)
	writeConfig(t, configPath, "[server\naddr =")

	if _, err := loadAppConfigFile(configPath); err == nil {
		t.Fatal("expected invalid TOML to fail")
	}
}

func TestAppConfigStoreReloadOnlyAppliesRuntimeFields(t *testing.T) {
	configPath := tempConfigPath(t)
	writeConfig(t, configPath, `
[app]
version = "old-version"

[database]
path = "old.db"

[[ai.providers]]
enabled = true
name = "old"
base_url = "https://old.example/v1"
api_key = "old-key"
model = "old-model"
timeout_seconds = 60
retry_count = 2

[question_bank]
api_key = "old-bank-key"
timeout_seconds = 30
retry_count = 0

[log]
task_dir = "old-tasks"
`)
	initial, err := loadAppConfigFile(configPath)
	if err != nil {
		t.Fatalf("load old config: %v", err)
	}
	store := newAppConfigStoreWithPath(initial, configPath)

	writeConfig(t, configPath, `
[app]
version = "new-version"

[database]
path = "new.db"

[[ai.providers]]
enabled = true
name = "new"
base_url = "https://new.example/v1/responses"
api_key = "new-key"
model = "new-model"
timeout_seconds = 30
retry_count = 1

[question_bank]
api_key = "new-bank-key"
timeout_seconds = 45
retry_count = 2

[log]
task_dir = "new-tasks"
`)
	if err := store.Reload(); err != nil {
		t.Fatalf("reload config: %v", err)
	}

	got := store.Current()
	if got.Database.Path != "old.db" {
		t.Fatalf("startup fields changed: %#v", got)
	}
	if got.App.Version != "new-version" {
		t.Fatalf("app version = %q, want reloaded value", got.App.Version)
	}
	if got.Log.TaskDir != "old-tasks" {
		t.Fatalf("log fields changed: %#v", got.Log)
	}
	if len(got.AI.Providers) != 1 || got.AI.Providers[0].Name != "new" || got.AI.Providers[0].EffectiveRetryCount() != 1 {
		t.Fatalf("AI providers = %#v, want reloaded value", got.AI.Providers)
	}
	if got.QuestionBank.APIKey != "new-bank-key" || got.QuestionBank.TimeoutSeconds != 45 || got.QuestionBank.EffectiveRetryCount() != 2 {
		t.Fatalf("question bank config = %#v, want reloaded value", got.QuestionBank)
	}
}

func TestAppConfigStorePersistWritesReloadableTOML(t *testing.T) {
	path := tempConfigPath(t)
	cfg := defaultAppConfig()
	store := newAppConfigStoreWithPath(cfg, path)
	originalPath := cfg.Database.Path
	cfg.Database.Path = "new.db"
	retries := 0
	cfg.AI.Providers = []AIProviderConfig{{Enabled: true, Name: "primary", BaseURL: "https://example.com/v1", APIKey: "key", Model: "model", TimeoutSeconds: 60, RetryCount: &retries}}
	bankRetries := 0
	cfg.QuestionBank = QuestionBankConfig{APIKey: "bank-key", TimeoutSeconds: 45, RetryCount: &bankRetries}
	if err := store.Persist(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadAppConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.AI.Providers) != 1 || loaded.AI.Providers[0].Name != "primary" || loaded.AI.Providers[0].EffectiveRetryCount() != 0 {
		t.Fatalf("AI config not persisted: %#v", loaded.AI.Providers)
	}
	if loaded.QuestionBank.APIKey != "bank-key" || loaded.QuestionBank.TimeoutSeconds != 45 || loaded.QuestionBank.EffectiveRetryCount() != 0 {
		t.Fatalf("question bank config not persisted: %#v", loaded.QuestionBank)
	}
	if loaded.Database.Path != "new.db" || store.Current().Database.Path != originalPath {
		t.Fatal("saved and running configuration do not respect reloadable fields")
	}
	if err := store.Reload(); err != nil {
		t.Fatal(err)
	}
	if store.Current().Database.Path != originalPath {
		t.Fatal("watcher reload applied startup configuration")
	}
}

func tempConfigPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "config.toml")
}

func writeConfig(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}
