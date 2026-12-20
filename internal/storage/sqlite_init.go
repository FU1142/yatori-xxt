package storage

import (
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"gorm.io/gorm"
	"time"
)

func SqliteInit(dbPath string) (result *gorm.DB, err error) {
	db, err := gorm.Open(SQLite(dbPath+"?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"), &gorm.Config{})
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
		&model.AccountPO{},
		&model.TaskPO{},
		&model.TaskPointCompletionPO{},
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

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return db, nil
}
