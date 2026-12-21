package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"

	"github.com/yatori-dev/yatori-xxt/internal/storage"

	"gorm.io/gorm/logger"
)

const databasePath = "yatori-local.db"

func Run(ctx context.Context, input io.Reader, output, diagnostics io.Writer) (result error) {
	databaseLock, err := storage.AcquireDatabaseLock(databasePath)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, databaseLock.Close()) }()
	db, err := storage.SqliteInit(databasePath)
	if err != nil {
		return fmt.Errorf("打开本地数据库失败: %w", err)
	}
	db.Logger = logger.New(log.New(diagnostics, "", log.LstdFlags), logger.Config{LogLevel: logger.Error, IgnoreRecordNotFoundError: true, ParameterizedQueries: true})
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("读取数据库连接失败: %w", err)
	}
	defer func() { result = errors.Join(result, sqlDB.Close()) }()
	app, err := newClient(db)
	if err != nil {
		return err
	}
	return app.runMenu(ctx, input, output)
}
