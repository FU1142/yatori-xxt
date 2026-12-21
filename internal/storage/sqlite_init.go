package storage

import (
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io"
	"log"
)

func SqliteInit(dbPath string) (result *gorm.DB, err error) {
	return sqliteInit(dbPath, logger.Default)
}
func sqliteInit(dbPath string, l logger.Interface) (result *gorm.DB, err error) {
	db, err := gorm.Open(SQLite(dbPath+"?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"), &gorm.Config{Logger: l})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, sqlDB.Close())
		}
	}()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	err = db.AutoMigrate(
		&model.AccountPO{}, &model.CookiePO{},
		&model.SettingPO{},
	)
	if err != nil {
		return nil, err
	}
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_type_platform_user
		ON accounts(account_type, platform_user_id)
		WHERE platform_user_id <> ''`).Error; err != nil {
		return nil, err
	}

	return db, nil
}

const LocalPath = "yatori-local.db"

func WithLocal(diagnostics io.Writer, run func(*gorm.DB) error) (result error) {
	databaseLock, err := AcquireDatabaseLock(LocalPath)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, databaseLock.Close()) }()
	db, err := sqliteInit(LocalPath, logger.New(log.New(diagnostics, "", log.LstdFlags), logger.Config{LogLevel: logger.Error, IgnoreRecordNotFoundError: true, ParameterizedQueries: true}))
	if err != nil {
		return fmt.Errorf("打开本地数据库失败: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("读取数据库连接失败: %w", err)
	}
	defer func() { result = errors.Join(result, sqlDB.Close()) }()
	return run(db)
}
