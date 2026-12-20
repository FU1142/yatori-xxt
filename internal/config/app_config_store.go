package config

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/pelletier/go-toml/v2"

	"github.com/fsnotify/fsnotify"
)

const appConfigReloadDebounce = 200 * time.Millisecond

type AppConfigStore struct {
	value      atomic.Value
	configPath string
}

func (s *AppConfigStore) Persist(cfg AppConfig) error {
	if s == nil {
		return nil
	}
	normalizeAppConfig(&cfg)
	if err := validateAppConfig(cfg); err != nil {
		return err
	}
	var values map[string]any
	if err := mapstructure.Decode(cfg, &values); err != nil {
		return err
	}
	b, err := toml.Marshal(values)
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.value.Store(applyReloadableAppConfig(s.Current(), cfg))
	return nil
}

func (s *AppConfigStore) Saved() (AppConfig, error) {
	return loadAppConfigFile(s.path())
}

func NewAppConfigStore(cfg AppConfig) *AppConfigStore {
	return newAppConfigStoreWithPath(cfg, configuredAppConfigPath())
}

func configuredAppConfigPath() string {
	if path := strings.TrimSpace(os.Getenv(appConfigEnv)); path != "" {
		return path
	}
	return appConfigPath
}

func newAppConfigStoreWithPath(cfg AppConfig, path string) *AppConfigStore {
	if path == "" {
		path = appConfigPath
	}
	store := &AppConfigStore{}
	store.value.Store(cfg)
	store.configPath = path
	return store
}

func (s *AppConfigStore) Current() AppConfig {
	if s == nil {
		return AppConfig{}
	}
	value := s.value.Load()
	if value == nil {
		return AppConfig{}
	}
	return value.(AppConfig)
}

func (s *AppConfigStore) Store(cfg AppConfig) {
	if s == nil {
		return
	}
	s.value.Store(cfg)
}

func (s *AppConfigStore) Reload() error {
	next, err := readAppConfigFile(s.path())
	if err != nil {
		return err
	}
	s.value.Store(applyReloadableAppConfig(s.Current(), next))
	return nil
}

func (s *AppConfigStore) Watch(ctx context.Context) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path())
	if dir == "" {
		dir = "."
	}
	if err := watcher.Add(dir); err != nil {
		_ = watcher.Close()
		return err
	}

	go s.watch(ctx, watcher)
	return nil
}

func (s *AppConfigStore) watch(ctx context.Context, watcher *fsnotify.Watcher) {
	defer watcher.Close()

	configPath := s.path()
	var timer *time.Timer
	var timerC <-chan time.Time
	reload := func() {
		if err := s.Reload(); err != nil {
			log.Printf("config reload failed: %v", err)
			return
		}
		log.Printf("config reloaded: %s", configPath)
	}

	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if !isAppConfigEvent(event, configPath) {
				continue
			}
			if timer == nil {
				timer = time.NewTimer(appConfigReloadDebounce)
				timerC = timer.C
				continue
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(appConfigReloadDebounce)
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("config watcher error: %v", err)
		case <-timerC:
			timerC = nil
			timer = nil
			reload()
		}
	}
}

func (s *AppConfigStore) path() string {
	if s == nil || s.configPath == "" {
		return appConfigPath
	}
	return s.configPath
}

func isAppConfigEvent(event fsnotify.Event, configPath string) bool {
	if filepath.Clean(event.Name) != filepath.Clean(configPath) {
		return false
	}
	return event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Rename)
}

func applyReloadableAppConfig(current AppConfig, next AppConfig) AppConfig {
	current.App = next.App
	current.Task = next.Task
	current.AI = next.AI
	current.QuestionBank = next.QuestionBank
	return current
}
