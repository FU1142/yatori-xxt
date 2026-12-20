package tui

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const sqliteSettingsKey = "app_settings"

type persistedSettings struct {
	Task         config.TaskConfig         `json:"task"`
	QuestionBank config.QuestionBankConfig `json:"question_bank"`
	AI           config.AIConfig           `json:"ai"`
}

func (l *client) loadSQLiteSettings() error {
	var row model.SettingPO
	err := l.db.Where("key = ?", sqliteSettingsKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.Value == "" {
		return nil
	}
	var saved persistedSettings
	if err := json.Unmarshal([]byte(row.Value), &saved); err != nil {
		return nil
	}
	cur := l.configStore.Current()
	if saved.Task.WorkerCount > 0 {
		cur.Task = saved.Task
	}
	cur.QuestionBank = saved.QuestionBank
	if cur.QuestionBank.TimeoutSeconds <= 0 {
		cur.QuestionBank.TimeoutSeconds = 30
	}
	cur.AI = saved.AI
	l.configStore.Store(cur)
	return nil
}

func (l *client) saveSQLiteSettings(cfg config.AppConfig) error {
	if cfg.Task.WorkerCount <= 0 {
		cfg.Task.WorkerCount = config.DefaultWorkerCount
	}
	if cfg.QuestionBank.TimeoutSeconds <= 0 {
		cfg.QuestionBank.TimeoutSeconds = 30
	}
	payload := persistedSettings{
		Task:         cfg.Task,
		QuestionBank: cfg.QuestionBank,
		AI:           cfg.AI,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	row := model.SettingPO{
		Key:       sqliteSettingsKey,
		Value:     string(raw),
		UpdatedAt: time.Now(),
	}
	if err := l.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return err
	}
	l.configStore.Store(cfg)
	return nil
}
