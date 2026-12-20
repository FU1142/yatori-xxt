package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

const appConfigPath = "config.toml"
const appConfigEnv = "YATORI_CONFIG"

type AppConfig struct {
	App          AppInfoConfig      `mapstructure:"app"`
	Task         TaskConfig         `mapstructure:"task"`
	Database     DatabaseConfig     `mapstructure:"database"`
	AI           AIConfig           `mapstructure:"ai"`
	QuestionBank QuestionBankConfig `mapstructure:"question_bank"`
	Log          LogConfig          `mapstructure:"log"`
}

type TaskConfig struct {
	WorkerCount int `mapstructure:"worker_count" json:"workerCount" toml:"worker_count"`
}

func (c TaskConfig) EffectiveWorkerCount() int {
	if c.WorkerCount <= 0 {
		return DefaultWorkerCount
	}
	return c.WorkerCount
}

type AIConfig struct {
	Providers []AIProviderConfig `mapstructure:"providers" json:"providers" toml:"providers"`
}

type AIProviderConfig struct {
	Enabled        bool   `mapstructure:"enabled" json:"enabled" toml:"enabled"`
	Name           string `mapstructure:"name" json:"name" toml:"name"`
	BaseURL        string `mapstructure:"base_url" json:"baseUrl" toml:"base_url"`
	APIKey         string `mapstructure:"api_key" json:"apiKey" toml:"api_key"`
	Model          string `mapstructure:"model" json:"model" toml:"model"`
	TimeoutSeconds int    `mapstructure:"timeout_seconds" json:"timeoutSeconds" toml:"timeout_seconds"`
	RetryCount     *int   `mapstructure:"retry_count" json:"retryCount" toml:"retry_count"`
}

func (provider AIProviderConfig) EffectiveRetryCount() int {
	if provider.RetryCount == nil {
		return 2
	}
	return *provider.RetryCount
}

type AppInfoConfig struct {
	Version string `mapstructure:"version"`
}

type DatabaseConfig struct {
	Path string `mapstructure:"path"`
}

type LogConfig struct {
	TaskDir string `mapstructure:"task_dir"`
}

func LoadAppConfig() (AppConfig, error) {
	path := strings.TrimSpace(os.Getenv(appConfigEnv))
	if path == "" {
		path = appConfigPath
	} else if _, err := os.Stat(path); err != nil {
		return AppConfig{}, fmt.Errorf("%s 指定的配置文件不可用: %w", appConfigEnv, err)
	}
	return loadAppConfigFile(path)
}

func loadAppConfigFile(path string) (AppConfig, error) {
	if err := ensureAppConfigFile(path); err != nil {
		return AppConfig{}, err
	}
	return readAppConfigFile(path)
}

func readAppConfigFile(path string) (AppConfig, error) {
	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("toml")
	setAppDefaults(v)

	if err := v.ReadInConfig(); err != nil {
		return AppConfig{}, err
	}
	var cfg AppConfig
	if err := v.Unmarshal(&cfg); err != nil {
		return AppConfig{}, err
	}
	normalizeAppConfig(&cfg)
	return cfg, validateAppConfig(cfg)
}

func setAppDefaults(v *viper.Viper) {
	defaults := defaultAppConfig()
	v.SetDefault("app.version", defaults.App.Version)
	v.SetDefault("task.worker_count", defaults.Task.WorkerCount)
	v.SetDefault("database.path", defaults.Database.Path)
	v.SetDefault("ai.providers", defaults.AI.Providers)
	v.SetDefault("question_bank.endpoints", defaults.QuestionBank.Endpoints)
	v.SetDefault("question_bank.api_key", defaults.QuestionBank.APIKey)
	v.SetDefault("question_bank.timeout_seconds", defaults.QuestionBank.TimeoutSeconds)
	v.SetDefault("question_bank.retry_count", defaults.QuestionBank.EffectiveRetryCount())
	v.SetDefault("log.task_dir", defaults.Log.TaskDir)
}

func defaultAppConfig() AppConfig {
	return AppConfig{
		App:          AppInfoConfig{Version: "dev"},
		Task:         TaskConfig{WorkerCount: DefaultWorkerCount},
		Database:     DatabaseConfig{Path: "yatori.db"},
		AI:           AIConfig{Providers: []AIProviderConfig{}},
		QuestionBank: defaultQuestionBankConfig(),
		Log:          LogConfig{TaskDir: "assets/log/tasks"},
	}
}

func ensureAppConfigFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(defaultAppConfigTOML())
	return errors.Join(writeErr, file.Close())
}

func normalizeAppConfig(cfg *AppConfig) {
	defaults := defaultAppConfig()
	cfg.App.Version = strings.TrimSpace(cfg.App.Version)
	if cfg.Task.WorkerCount == 0 {
		cfg.Task.WorkerCount = DefaultWorkerCount
	}
	cfg.Database.Path = strings.TrimSpace(cfg.Database.Path)
	normalizeQuestionBankConfig(&cfg.QuestionBank)
	for i := range cfg.AI.Providers {
		provider := &cfg.AI.Providers[i]
		provider.Name = strings.TrimSpace(provider.Name)
		provider.BaseURL = strings.TrimSpace(provider.BaseURL)
		provider.APIKey = strings.TrimSpace(provider.APIKey)
		provider.Model = strings.TrimSpace(provider.Model)
		if provider.TimeoutSeconds == 0 {
			provider.TimeoutSeconds = 60
		}
		if provider.RetryCount == nil {
			retries := 2
			provider.RetryCount = &retries
		}
	}
	cfg.Log.TaskDir = strings.TrimSpace(cfg.Log.TaskDir)
	if cfg.App.Version == "" {
		cfg.App.Version = defaults.App.Version
	}
	if cfg.Database.Path == "" {
		cfg.Database.Path = defaults.Database.Path
	}
	if cfg.Log.TaskDir == "" {
		cfg.Log.TaskDir = defaults.Log.TaskDir
	}
}

func validateAppConfig(cfg AppConfig) error {
	if cfg.Task.WorkerCount < 1 {
		return errors.New("task.worker_count 必须大于等于 1")
	}
	if err := validateQuestionBankConfig(cfg.QuestionBank); err != nil {
		return err
	}
	providerNames := make(map[string]struct{}, len(cfg.AI.Providers))
	for i, provider := range cfg.AI.Providers {
		if !provider.Enabled {
			continue
		}
		if provider.Name == "" || provider.BaseURL == "" || provider.APIKey == "" || provider.Model == "" {
			return fmt.Errorf("ai.providers[%d] 启用时名称、base_url、api_key 和 model 不能为空", i)
		}
		name := strings.ToLower(provider.Name)
		if _, exists := providerNames[name]; exists {
			return fmt.Errorf("ai.providers 名称重复: %s", provider.Name)
		}
		providerNames[name] = struct{}{}
		if _, err := question.NormalizeAIURL(provider.BaseURL, "auto"); err != nil {
			return fmt.Errorf("ai.providers[%d].base_url 无效: %w", i, err)
		}
		if provider.TimeoutSeconds < 1 || provider.TimeoutSeconds > 600 {
			return fmt.Errorf("ai.providers[%d].timeout_seconds 必须在 1 到 600 之间", i)
		}
		if retries := provider.EffectiveRetryCount(); retries < 0 || retries > 10 {
			return fmt.Errorf("ai.providers[%d].retry_count 必须在 0 到 10 之间", i)
		}
	}
	return nil
}

func defaultAppConfigTOML() string {
	defaults := defaultAppConfig()
	return fmt.Sprintf(`# 应用信息
[app]
version = %q

# 任务并发配置
[task]
# 默认 worker 并发数（可按任务显式覆盖）
worker_count = %d

# SQLite 数据库配置
[database]
# 数据库文件路径。相对路径会基于项目启动目录。
path = %q

# 外部 AI。题库未配置或查询失败时调用，失败后回退学习通 AI。
[ai]
providers = []

# 外部题库（可选）。按 endpoints 顺序请求，未配置时直接跳过。
[question_bank]
endpoints = []
api_key = ""
timeout_seconds = 30
# 首次请求之后的额外尝试次数；超时重试可能重复消耗查询额度。
retry_count = 1

# 任务日志配置
[log]
# 每个任务会写入一个独立日志文件，文件名为任务 ID。
task_dir = %q

`,
		defaults.App.Version,
		defaults.Task.WorkerCount,
		defaults.Database.Path,
		defaults.Log.TaskDir,
	)
}
