package application

import (
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
)

func TestDeleteAccountUpdatesActiveAccount(t *testing.T) {
	db, err := storage.SqliteInit(t.TempDir() + "/local.db")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	app, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	first := model.AccountPO{ID: "first", AccountType: account.SupportedPlatform, Account: "one"}
	second := model.AccountPO{ID: "second", AccountType: account.SupportedPlatform, Account: "two"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	app.settings.ActiveID = first.ID
	if err := db.Save(&app.settings).Error; err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteAccount(first.ID); err != nil {
		t.Fatal(err)
	}
	var got model.SettingPO
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatal(err)
	}
	if got.ActiveID != second.ID {
		t.Fatalf("active account=%q, want %q", got.ActiveID, second.ID)
	}
	var deleted model.AccountPO
	if err := db.First(&deleted, "id = ?", first.ID).Error; err == nil {
		t.Fatal("deleted account still exists")
	}
}

func TestSaveSettingsValidatesAndPersists(t *testing.T) {
	db, err := storage.SqliteInit(t.TempDir() + "/local.db")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	app, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.Settings()
	cfg.WorkerCount = 7
	if err := app.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if app.Settings().WorkerCount != 7 {
		t.Fatalf("workers=%d", app.Settings().WorkerCount)
	}
	cfg.WorkerCount = 0
	if err := app.SaveSettings(cfg); err == nil {
		t.Fatal("invalid settings were saved")
	}
}
