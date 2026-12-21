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

func closeTestDBNow(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db pool: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close db pool: %v", err)
	}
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
	if got := sqlDB.Stats().MaxOpenConnections; got != 50 {
		t.Fatalf("max open conns = %d, want 50", got)
	}
	for range 3 {
		connection, err := sqlDB.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := connection.Close(); err != nil {
				t.Error(err)
			}
		})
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
		if foreignKeys != 1 || busyTimeout != 5000 || journalMode != "wal" {
			t.Fatalf("pooled connection settings = foreign_keys %d, busy_timeout %d, journal_mode %q", foreignKeys, busyTimeout, journalMode)
		}
	}
	for _, table := range []string{
		"accounts", "tasks", "task_point_completions",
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
	if !db.Migrator().HasColumn(&model.AccountPO{}, "session_cookies") {
		t.Fatal("accounts.session_cookies column was not created")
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

func TestTaskMetricsMigrationDoesNotBackfillHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := gorm.Open(SQLite(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Exec(`CREATE TABLE tasks (id TEXT PRIMARY KEY, owner_user_id TEXT NOT NULL, account_id TEXT NOT NULL, status TEXT NOT NULL, auto_resume NUMERIC NOT NULL, config_snapshot_json TEXT NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := legacy.Exec(`INSERT INTO tasks VALUES ('old', 'u', 'a', 'success', 1, '{}')`).Error; err != nil {
		t.Fatal(err)
	}
	closeTestDBNow(t, legacy)
	db, err := SqliteInit(path)
	if err != nil {
		t.Fatal(err)
	}
	closeTestDB(t, db)
	var row model.TaskPO
	if err := db.First(&row, "id = ?", "old").Error; err != nil {
		t.Fatal(err)
	}
	if row.ManuallyStopped || row.MetricsRecorded || row.CompletedTaskPoints != 0 || row.ActiveMilliseconds != 0 {
		t.Fatalf("legacy task = %+v", row)
	}
	if row.ProgressSummaryJSON != "" || row.TaskKind != "" || row.CourseNamesJSON != "[]" || row.CourseIdentifiersJSON != "[]" {
		t.Fatalf("legacy task metadata defaults = %+v", row)
	}
	if !db.Migrator().HasTable(&model.TaskPointCompletionPO{}) {
		t.Fatal("missing completion table")
	}
}

func TestSqliteInitReportsBadPath(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "missing", "test.db")

	if _, err := SqliteInit(dbPath); err == nil {
		t.Fatal("expected sqlite init to fail when parent directory is missing")
	}
}

func TestSqliteInitPreservesLegacyStudyHistoryWithoutBackfillingProxyQuota(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-quota.db")
	legacyDB, err := gorm.Open(SQLite(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if err := legacyDB.Exec(`CREATE TABLE daily_study_quotas (
		account_id TEXT NOT NULL,
		study_date TEXT NOT NULL,
		used_minutes INTEGER NOT NULL,
		created_at DATETIME,
		updated_at DATETIME,
		PRIMARY KEY (account_id, study_date)
	)`).Error; err != nil {
		t.Fatalf("create legacy quota: %v", err)
	}
	if err := legacyDB.Exec(`INSERT INTO daily_study_quotas (account_id, study_date, used_minutes)
		VALUES (?, ?, ?)`, "account-1", "2026-08-03", 5).Error; err != nil {
		t.Fatalf("insert legacy quota: %v", err)
	}
	closeTestDBNow(t, legacyDB)

	db, err := SqliteInit(dbPath)
	if err != nil {
		t.Fatalf("sqlite init legacy quota: %v", err)
	}
	closeTestDB(t, db)
	var minutes int
	if err := db.Raw("SELECT used_minutes FROM daily_study_quotas WHERE account_id = ?", "account-1").Scan(&minutes).Error; err != nil || minutes != 5 {
		t.Fatalf("legacy usage = %d: %v", minutes, err)
	}
	for _, table := range []string{"proxy_study_quotas", "proxy_study_quota_events", "proxy_pool_rounds"} {
		if db.Migrator().HasTable(table) {
			t.Fatalf("obsolete table %s was created", table)
		}
	}
}

func TestSqliteInitSkipsObsoleteLegacyColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fresh.db")
	db, err := SqliteInit(dbPath)
	if err != nil {
		t.Fatalf("sqlite init: %v", err)
	}
	closeTestDB(t, db)
	if db.Migrator().HasColumn(&model.AccountPO{}, "task_proxy_node") {
		t.Fatal("accounts.task_proxy_node should not exist")
	}
	if db.Migrator().HasColumn(&model.TaskPO{}, "queued_at") {
		t.Fatal("tasks.queued_at should not exist")
	}
	if db.Migrator().HasColumn(&model.TaskPO{}, "quota_resume_at") {
		t.Fatal("tasks.quota_resume_at should not exist")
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
