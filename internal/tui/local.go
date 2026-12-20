package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/storage"

	"gorm.io/gorm/logger"
)

func Run(ctx context.Context, input io.Reader, output, diagnostics io.Writer) (result error) {
	cfg, err := config.LoadAppConfig()
	if err != nil {
		return fmt.Errorf("读取配置失败: %w", err)
	}
	databaseLock, err := storage.AcquireDatabaseLock(cfg.Database.Path)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, databaseLock.Close()) }()
	db, err := storage.SqliteInit(cfg.Database.Path)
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
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		app.taskManager.PrepareRestart(0)
	}()
	if err := app.configStore.Watch(ctx); err != nil {
		return fmt.Errorf("监听配置失败: %w", err)
	}
	app.taskManager.RecoverRunningTasks()
	return app.runMenu(ctx, input, output)
}
