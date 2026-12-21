package xxt

import (
	"context"
	"errors"
	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/storage"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"gorm.io/gorm"
)

func TestProviderUsesValidCookieAndReturnsIsolatedCaches(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "valid"}})
	provider := NewProvider(service)
	var loginCalls int32
	provider.login = func(context.Context, *xxtapi.Session) error {
		atomic.AddInt32(&loginCalls, 1)
		return nil
	}
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		if cookieValue(cache.GetCookies(), "UID") != "valid" {
			return nil, ErrSessionExpired
		}
		return &Identity{PlatformUserID: "puid-valid", Phone: "18800000000"}, nil
	}
	first, err := provider.Acquire(context.Background(), accountID)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	second, err := provider.Acquire(context.Background(), accountID)
	if err != nil {
		t.Fatalf("second Acquire: %v", err)
	}
	first.GetCookies()[0].Value = "mutated"
	if cookieValue(second.GetCookies(), "UID") != "valid" || atomic.LoadInt32(&loginCalls) != 0 {
		t.Fatalf("second cookies = %#v, login calls = %d", second.GetCookies(), loginCalls)
	}
	third, err := provider.Acquire(context.Background(), accountID)
	if err != nil || cookieValue(third.GetCookies(), "UID") != "valid" {
		t.Fatalf("provider cached cookies = %#v, err = %v", third, err)
	}
}

func TestAccountClientsDoNotShareSessionsAcrossAccountsOrWorkers(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountA := seedSessionAccount(t, service, "18800000001", "password-a", []*http.Cookie{{Name: "UID", Value: "uid-a"}})
	accountB := seedSessionAccount(t, service, "18800000002", "password-b", []*http.Cookie{{Name: "UID", Value: "uid-b"}})
	provider := NewProvider(service)
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		return &Identity{PlatformUserID: cookieValue(cache.GetCookies(), "UID")}, nil
	}
	clientA := provider.Client(accountA)
	clientB := provider.Client(accountB)

	workerA, err := clientA.Acquire(context.Background())
	if err != nil {
		t.Fatalf("account A acquire: %v", err)
	}
	workerB, err := clientB.Acquire(context.Background())
	if err != nil {
		t.Fatalf("account B acquire: %v", err)
	}
	if cookieValue(workerB.GetCookies(), "UID") != "uid-b" {
		t.Fatalf("account B initial cookies = %#v", workerB.GetCookies())
	}
	workerA.GetCookies()[0].Value = "mutated-a"
	workerA.UserID = "mutated-user-a"

	secondWorkerA, err := clientA.Acquire(context.Background())
	if err != nil {
		t.Fatalf("second account A acquire: %v", err)
	}
	secondWorkerB, err := clientB.Acquire(context.Background())
	if err != nil {
		t.Fatalf("second account B acquire: %v", err)
	}
	if clientA.AccountID() != accountA || clientB.AccountID() != accountB {
		t.Fatalf("client account IDs = %q, %q", clientA.AccountID(), clientB.AccountID())
	}
	if cookieValue(secondWorkerA.GetCookies(), "UID") != "uid-a" || secondWorkerA.UserID != "uid-a" {
		t.Fatalf("account A worker state leaked: cookies=%#v userID=%q", secondWorkerA.GetCookies(), secondWorkerA.UserID)
	}
	if cookieValue(secondWorkerB.GetCookies(), "UID") != "uid-b" || secondWorkerB.UserID != "uid-b" {
		t.Fatalf("account B worker state leaked: cookies=%#v userID=%q", secondWorkerB.GetCookies(), secondWorkerB.UserID)
	}
	if _, err := clientA.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh account A: %v", err)
	}
	refreshedWorkerB, err := clientB.WorkerSession(context.Background())
	if err != nil || refreshedWorkerB.UserID != "uid-b" || cookieValue(refreshedWorkerB.GetCookies(), "UID") != "uid-b" {
		t.Fatalf("refreshing account A affected account B: session=%#v err=%v", refreshedWorkerB, err)
	}
}

func TestProviderRevalidatesOnlyAfterValidationTTL(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "valid"}})
	provider := NewProvider(service)
	now := time.Now()
	provider.now = func() time.Time { return now }
	var validateCalls int
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		validateCalls++
		if cookieValue(cache.GetCookies(), "UID") != "valid" {
			return nil, ErrSessionExpired
		}
		return &Identity{PlatformUserID: "puid-valid", Phone: "18800000000"}, nil
	}

	if _, err := provider.Acquire(context.Background(), accountID); err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	now = now.Add(validationTTL - time.Second)
	if _, err := provider.Acquire(context.Background(), accountID); err != nil {
		t.Fatalf("cached Acquire: %v", err)
	}
	if validateCalls != 1 {
		t.Fatalf("validate calls before TTL = %d, want 1", validateCalls)
	}

	now = now.Add(2 * time.Second)
	if _, err := provider.Acquire(context.Background(), accountID); err != nil {
		t.Fatalf("expired Acquire: %v", err)
	}
	if validateCalls != 2 {
		t.Fatalf("validate calls after TTL = %d, want 2", validateCalls)
	}
}

func TestProviderRelogsInOnlyOnceAndPersistsCookies(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "expired"}})
	provider := NewProvider(service)
	var loginCalls int32
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		if cookieValue(cache.GetCookies(), "UID") != "fresh" {
			return nil, ErrSessionExpired
		}
		return &Identity{PlatformUserID: "puid-fresh", Phone: "18800000000"}, nil
	}
	provider.login = func(_ context.Context, cache *xxtapi.Session) error {
		atomic.AddInt32(&loginCalls, 1)
		time.Sleep(20 * time.Millisecond)
		cache.SetCookies([]*http.Cookie{{Name: "UID", Value: "fresh", Domain: ".chaoxing.com", Path: "/"}})
		return nil
	}
	const workers = 12
	var wg sync.WaitGroup
	errorsCh := make(chan error, workers)
	for index := 0; index < workers; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cache, err := provider.Acquire(context.Background(), accountID)
			if err == nil && cookieValue(cache.GetCookies(), "UID") != "fresh" {
				err = errors.New("missing fresh cookie")
			}
			errorsCh <- err
		}()
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatalf("Acquire: %v", err)
		}
	}
	if atomic.LoadInt32(&loginCalls) != 1 {
		t.Fatalf("login calls = %d, want 1", loginCalls)
	}
	_, cookies, err := service.LoadLearningSession(accountID)
	if err != nil || cookieValue(cookies, "UID") != "fresh" {
		t.Fatalf("stored cookies = %#v, err = %v", cookies, err)
	}
}

func TestProviderReturnsSessionExpiredForQRAccount(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "20260001", "", []*http.Cookie{{Name: "UID", Value: "expired"}})
	provider := NewProvider(service)
	provider.validate = func(context.Context, *xxtapi.Session) (*Identity, error) {
		return nil, ErrSessionExpired
	}
	provider.login = func(context.Context, *xxtapi.Session) error {
		t.Fatal("password login must not run for QR account")
		return nil
	}
	if _, err := provider.Acquire(context.Background(), accountID); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("Acquire error = %v", err)
	}
}

func TestProviderInvalidationRejectsLateValidation(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "old"}})
	provider := NewProvider(service)
	started := make(chan struct{})
	release := make(chan struct{})
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		value := cookieValue(cache.GetCookies(), "UID")
		if value == "old" {
			close(started)
			<-release
		}
		return &Identity{PlatformUserID: value}, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := provider.Acquire(context.Background(), accountID)
		done <- err
	}()
	<-started
	seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "new"}})
	provider.Invalidate(accountID)
	fresh, err := provider.Acquire(context.Background(), accountID)
	if err != nil || cookieValue(fresh.GetCookies(), "UID") != "new" {
		close(release)
		t.Fatalf("fresh acquire = %#v, error = %v", fresh, err)
	}
	close(release)
	if err := <-done; !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("invalidated acquire error = %v, want session expired", err)
	}
	cached, err := provider.Acquire(context.Background(), accountID)
	if err != nil || cookieValue(cached.GetCookies(), "UID") != "new" {
		t.Fatalf("late validation replaced the new session: %#v, error = %v", cached, err)
	}
}

func TestProviderLateReloginDoesNotOverwriteNewLogin(t *testing.T) {
	service := newSessionTestAccountService(t)
	accountID := seedSessionAccount(t, service, "18800000000", "password", []*http.Cookie{{Name: "UID", Value: "expired"}})
	provider := NewProvider(service)
	started := make(chan struct{})
	release := make(chan struct{})
	provider.validate = func(_ context.Context, cache *xxtapi.Session) (*Identity, error) {
		value := cookieValue(cache.GetCookies(), "UID")
		if value == "expired" {
			return nil, ErrSessionExpired
		}
		return &Identity{PlatformUserID: "puid-18800000000"}, nil
	}
	provider.login = func(_ context.Context, cache *xxtapi.Session) error {
		close(started)
		<-release
		cache.SetCookies([]*http.Cookie{{Name: "UID", Value: "late-relogin"}})
		return nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := provider.Acquire(context.Background(), accountID)
		done <- err
	}()
	<-started
	seedSessionAccount(t, service, "18800000000", "new-password", []*http.Cookie{{Name: "UID", Value: "new-login"}})
	provider.Invalidate(accountID)
	fresh, err := provider.Acquire(context.Background(), accountID)
	if err != nil || cookieValue(fresh.GetCookies(), "UID") != "new-login" {
		close(release)
		t.Fatalf("fresh acquire = %#v, error = %v", fresh, err)
	}
	close(release)
	if err := <-done; !errors.Is(err, accountpkg.ErrLearningSessionChanged) {
		t.Fatalf("late login error = %v, want session changed", err)
	}
	stored, cookies, err := service.LoadLearningSession(accountID)
	if err != nil || stored.Password != "new-password" || cookieValue(cookies, "UID") != "new-login" {
		t.Fatalf("late login replaced stored credentials/session: %#v, %#v, error = %v", stored, cookies, err)
	}
	cached, err := provider.Acquire(context.Background(), accountID)
	if err != nil || cached.Password != "new-password" || cookieValue(cached.GetCookies(), "UID") != "new-login" {
		t.Fatalf("late login replaced cached session: %#v, error = %v", cached, err)
	}
}

func newSessionTestAccountService(t *testing.T) *accountpkg.Service {
	t.Helper()
	db, err := gorm.Open(storage.SQLite("file:session-"+strings.ReplaceAll(t.Name(), "/", "-")+"?mode=memory&cache=shared"), &gorm.Config{})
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
	if err := db.AutoMigrate(&model.AccountPO{}, &model.CookiePO{}); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	return accountpkg.NewService(db)
}

func seedSessionAccount(t *testing.T, service *accountpkg.Service, loginAccount, password string, cookies []*http.Cookie) string {
	t.Helper()
	input := accountpkg.EnsureLearningAccountInput{LoginAccount: loginAccount, PlatformUserID: "puid-" + loginAccount, Cookies: cookies}
	if password != "" {
		input.Password = &password
	}
	accountPO, err := service.EnsureLearningAccountWithSession(input)
	if err != nil {
		t.Fatalf("seed account: %v", err)
	}
	return accountPO.ID
}

func cookieValue(cookies []*http.Cookie, name string) string {
	for _, cookie := range cookies {
		if cookie != nil && cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}
