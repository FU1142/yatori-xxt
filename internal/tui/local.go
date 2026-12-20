package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/storage"

	"gorm.io/gorm/logger"
)

const databasePath = "yatori.db"

func defaultRuntimeConfig() config.AppConfig {
	retry := 1
	return config.AppConfig{
		App:  config.AppInfoConfig{Version: "local"},
		Task: config.TaskConfig{WorkerCount: config.DefaultWorkerCount},
		QuestionBank: config.QuestionBankConfig{
			TimeoutSeconds: 30,
			RetryCount:     &retry,
		},
	}
}

func Run(ctx context.Context, input io.Reader, output, diagnostics io.Writer) (result error) {
	cfg := defaultRuntimeConfig()
	if strings.TrimSpace(os.Getenv("YATORI_CONFIG")) != "" {
		loaded, err := config.LoadAppConfig()
		if err != nil {
			return fmt.Errorf("读取配置失败: %w", err)
		}
		cfg = loaded
	}
	databaseLock, err := storage.AcquireDatabaseLock(databasePath)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, databaseLock.Close()) }()
	db, err := storage.SqliteInit(databasePath)
	if err != nil {
		return fmt.Errorf("打开本地数据库失败: %w", err)
	}
	db.Logger = logger.New(log.New(diagnostics, "", log.LstdFlags), logger.Config{LogLevel: logger.Warn})
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("读取数据库连接失败: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	defer func() { result = errors.Join(result, sqlDB.Close()) }()
	app, err := newClient(db, cfg)
	if err != nil {
		return err
	}
	if err := app.loadSQLiteSettings(); err != nil {
		return fmt.Errorf("读取本地设置失败: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		app.taskManager.PrepareRestart(0)
	}()
	app.taskManager.RecoverRunningTasks()
	return app.runMenu(ctx, input, output)
}
