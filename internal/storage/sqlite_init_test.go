package storage

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
)

func closeTestDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db pool: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close db pool: %v", err)
		}
	})
}

func TestSqliteInitCreatesTables(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")

	db, err := SqliteInit(dbPath)
	if err != nil {
		t.Fatalf("sqlite init: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db pool: %v", err)
	}
	closeTestDB(t, db)
	if got := sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("max open conns = %d, want 1", got)
	}
	{
		connection, err := sqlDB.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var foreignKeys, busyTimeout int
		var journalMode string
		if err := connection.QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatal(err)
		}
		if err := connection.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatal(err)
		}
		if err := connection.QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			t.Fatal(err)
		}
		if err := connection.Close(); err != nil {
			t.Fatal(err)
		}
		if foreignKeys != 1 || busyTimeout != 5000 || journalMode != "wal" {
			t.Fatalf("pooled connection settings = foreign_keys %d, busy_timeout %d, journal_mode %q", foreignKeys, busyTimeout, journalMode)
		}
	}
	for _, table := range []string{
		"accounts", "cookies", "settings",
	} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("sqlite init did not create table %s", table)
		}
	}

	if db.Migrator().HasTable("users") || db.Migrator().HasTable("notification_emails") || db.Migrator().HasTable("audit_outbox") {
		t.Fatal("obsolete tables were created")
	}
	if !db.Migrator().HasColumn(&model.AccountPO{}, "avatar_url") {
		t.Fatal("accounts.avatar_url column was not created")
	}
	if !db.Migrator().HasColumn(&model.AccountPO{}, "school_name") {
		t.Fatal("accounts.school_name column was not created")
	}
	if db.Migrator().HasColumn(&model.AccountPO{}, "session_cookies") || db.Migrator().HasTable("tasks") || db.Migrator().HasTable("task_point_completions") || !db.Migrator().HasColumn(&model.SettingPO{}, "worker_count") {
		t.Fatal("unexpected local database schema")
	}
	if !db.Migrator().HasColumn(&model.AccountPO{}, "session_updated_at") {
		t.Fatal("accounts.session_updated_at column was not created")
	}
	if !db.Migrator().HasColumn(&model.AccountPO{}, "platform_user_id") {
		t.Fatal("accounts.platform_user_id column was not created")
	}
	var indexSQL string
	if err := db.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?", "idx_accounts_type_platform_user").Scan(&indexSQL).Error; err != nil {
		t.Fatalf("load platform user index: %v", err)
	}
	if indexSQL == "" {
		t.Fatal("partial unique platform user index was not created")
	}
}

func TestSqliteInitReportsBadPath(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "missing", "test.db")

	if _, err := SqliteInit(dbPath); err == nil {
		t.Fatal("expected sqlite init to fail when parent directory is missing")
	}
}

func TestDatabaseLockReleasesOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.db")
	first, err := AcquireDatabaseLock(path)
	if err != nil {
		t.Fatal(err)
	}
	other, err := AcquireDatabaseLock(path)
	if other != nil {
		other.Close()
	}
	if closeErr := first.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, ErrDatabaseInUse) {
		t.Fatalf("second lock: %v", err)
	}
	next, err := AcquireDatabaseLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
}
