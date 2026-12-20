package account

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"

	"gorm.io/gorm"
)

func TestSessionCookieRoundTrip(t *testing.T) {
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	original := []*http.Cookie{{
		Name: "UID", Value: "cookie-value", Domain: ".chaoxing.com", Path: "/passport",
		Expires: expires, MaxAge: 3600, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}}
	encoded, err := encodeCookies(original)
	if err != nil {
		t.Fatalf("encode cookies: %v", err)
	}
	if !strings.Contains(encoded, "cookie-value") {
		t.Fatalf("plain cookie storage = %q", encoded)
	}
	decoded, err := decodeCookies(encoded)
	if err != nil {
		t.Fatalf("decode cookies: %v", err)
	}
	if len(decoded) != 1 {
		t.Fatalf("cookies = %#v", decoded)
	}
	got := decoded[0]
	if got.Name != original[0].Name || got.Value != original[0].Value || got.Domain != original[0].Domain || got.Path != original[0].Path || !got.Expires.Equal(expires) || got.MaxAge != 3600 || !got.Secure || !got.HttpOnly || got.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie round trip = %#v", got)
	}
}

func TestEnsureLearningAccountMergesIdentityAndPreservesPassword(t *testing.T) {
	service, db := newAccountTestService(t)
	password := "password-secret"
	accountPO, err := service.EnsureLearningAccountWithSession(EnsureLearningAccountInput{
		LoginAccount: "18800000000", Password: &password, Name: "旧名称",
	})
	if err != nil {
		t.Fatalf("password account: %v", err)
	}
	cookies := []*http.Cookie{{Name: "UID", Value: "puid-1", Domain: ".chaoxing.com", Path: "/"}}
	merged, err := service.EnsureLearningAccountWithSession(EnsureLearningAccountInput{
		LoginAccount: "18800000000", PlatformUserID: "puid-1", Name: "新名称", Cookies: cookies,
	})
	if err != nil {
		t.Fatalf("qr account: %v", err)
	}
	if merged.ID != accountPO.ID || merged.Password != password || merged.Name != "新名称" || merged.PlatformUserID != "puid-1" {
		t.Fatalf("merged account = %#v", merged)
	}
	mergedAgain, err := service.EnsureLearningAccountWithSession(EnsureLearningAccountInput{
		LoginAccount: "20260001", PlatformUserID: "puid-1", Name: "扫码名称", Cookies: cookies,
	})
	if err != nil {
		t.Fatalf("puid account: %v", err)
	}
	if mergedAgain.ID != accountPO.ID || mergedAgain.Account != "18800000000" || mergedAgain.Password != password {
		t.Fatalf("puid merge changed credentials: %#v", mergedAgain)
	}
	var accountCount int64
	db.Model(&model.AccountPO{}).Count(&accountCount)
	if accountCount != 1 {
		t.Fatalf("accounts = %d, want 1", accountCount)
	}
	loaded, loadedCookies, err := service.LoadLearningSession(accountPO.ID)
	if err != nil {
		t.Fatalf("LoadLearningSession: %v", err)
	}
	if loaded.Password != password || len(loadedCookies) != 1 || loadedCookies[0].Value != "puid-1" {
		t.Fatalf("loaded = %#v, cookies = %#v", loaded, loadedCookies)
	}
	if loaded.SessionCookies != "" {
		t.Fatalf("session cookies leaked in loaded account: %q", loaded.SessionCookies)
	}
}

func TestUpdateLearningSessionRejectsStaleSnapshots(t *testing.T) {
	for _, withCookies := range []bool{false, true} {
		name := "without previous cookies"
		if withCookies {
			name = "with previous cookies"
		}
		t.Run(name, func(t *testing.T) {
			service, _ := newAccountTestService(t)
			input := EnsureLearningAccountInput{LoginAccount: "18800000000"}
			if withCookies {
				input.Cookies = []*http.Cookie{{Name: "UID", Value: "old"}}
			}
			accountPO, err := service.EnsureLearningAccountWithSession(input)
			if err != nil {
				t.Fatal(err)
			}
			before, _, err := service.LoadLearningSession(accountPO.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.UpdateLearningSession(accountPO.ID, []*http.Cookie{{Name: "UID", Value: "new"}}, "uid-new", before.SessionUpdatedAt); err != nil {
				t.Fatalf("update current snapshot: %v", err)
			}
			if err := service.UpdateLearningSession(accountPO.ID, []*http.Cookie{{Name: "UID", Value: "stale"}}, "uid-stale", before.SessionUpdatedAt); !errors.Is(err, ErrLearningSessionChanged) {
				t.Fatalf("stale snapshot update = %v, want session changed", err)
			}
			after, cookies, err := service.LoadLearningSession(accountPO.ID)
			if err != nil || len(cookies) != 1 || cookies[0].Value != "new" || after.PlatformUserID != "uid-new" {
				t.Fatalf("stale snapshot changed stored session: %#v, %#v, error = %v", after, cookies, err)
			}
		})
	}
}

func newAccountTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(storage.SQLite("file:account-"+strings.ReplaceAll(t.Name(), "/", "-")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get db connection: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	})
	if err := db.AutoMigrate(&model.AccountPO{}, &model.TaskPO{}); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	return NewService(db), db
}
