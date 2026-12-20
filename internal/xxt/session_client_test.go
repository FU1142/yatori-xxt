package xxt

import (
	"context"
	"errors"
	"net/http"
	"testing"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type recordingAcquirer struct {
	accountIDs []string
	session    *xxtapi.Session
}

func (a *recordingAcquirer) Acquire(_ context.Context, accountID string) (*xxtapi.Session, error) {
	a.accountIDs = append(a.accountIDs, accountID)
	if a.session != nil {
		return a.session, nil
	}
	return &xxtapi.Session{Name: accountID}, nil
}

type recordingInvalidator struct {
	*recordingAcquirer
	invalidated []string
}

func (a *recordingInvalidator) Invalidate(accountID string) {
	a.invalidated = append(a.invalidated, accountID)
}

func TestClientBindsAcquireToOneAccount(t *testing.T) {
	acquirer := &recordingAcquirer{}
	first := NewClient(acquirer, "account-a")
	second := NewClient(acquirer, "account-b")

	if _, err := first.Acquire(context.Background()); err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if _, err := second.Acquire(context.Background()); err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if first.AccountID() != "account-a" || second.AccountID() != "account-b" {
		t.Fatalf("client account IDs = %q, %q", first.AccountID(), second.AccountID())
	}
	if len(acquirer.accountIDs) != 2 || acquirer.accountIDs[0] != "account-a" || acquirer.accountIDs[1] != "account-b" {
		t.Fatalf("acquire account IDs = %#v", acquirer.accountIDs)
	}
}

func TestClientReturnsIndependentWorkerSessions(t *testing.T) {
	shared := &xxtapi.Session{Name: "account-a", UserID: "user-a"}
	shared.SetCookies([]*http.Cookie{{Name: "UID", Value: "uid-a"}})
	acquirer := &recordingAcquirer{session: shared}
	client := NewClient(acquirer, "account-a")

	first, err := client.WorkerSession(context.Background())
	if err != nil {
		t.Fatalf("first worker session: %v", err)
	}
	first.GetCookies()[0].Value = "mutated"
	first.UserID = "mutated-user"
	second, err := client.WorkerSession(context.Background())
	if err != nil {
		t.Fatalf("second worker session: %v", err)
	}
	if first == second || second.UserID != "user-a" || cookieValue(second.GetCookies(), "UID") != "uid-a" || cookieValue(shared.GetCookies(), "UID") != "uid-a" {
		t.Fatalf("worker session state leaked: first=%p second=%p shared=%#v secondUser=%q secondCookies=%#v", first, second, shared.GetCookies(), second.UserID, second.GetCookies())
	}
}

func TestClientRefreshInvalidatesOnlyBoundAccount(t *testing.T) {
	acquirer := &recordingInvalidator{recordingAcquirer: &recordingAcquirer{}}
	client := NewClient(acquirer, "account-a")
	if _, err := client.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(acquirer.invalidated) != 1 || acquirer.invalidated[0] != "account-a" || len(acquirer.accountIDs) != 1 || acquirer.accountIDs[0] != "account-a" {
		t.Fatalf("invalidated=%#v acquired=%#v", acquirer.invalidated, acquirer.accountIDs)
	}
}

func TestClientRefreshDoesNotInvalidateWhenContextIsCanceled(t *testing.T) {
	acquirer := &recordingInvalidator{recordingAcquirer: &recordingAcquirer{}}
	client := NewClient(acquirer, "account-a")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Refresh(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("refresh error = %v, want context canceled", err)
	}
	if len(acquirer.invalidated) != 0 || len(acquirer.accountIDs) != 0 {
		t.Fatalf("canceled refresh changed provider state: invalidated=%#v acquired=%#v", acquirer.invalidated, acquirer.accountIDs)
	}
}

func TestClientRejectsMissingAccountOrProvider(t *testing.T) {
	if _, err := (*Client)(nil).Acquire(context.Background()); err == nil {
		t.Fatal("nil client should fail")
	}
	if _, err := NewClient(&recordingAcquirer{}, "").Acquire(context.Background()); err == nil {
		t.Fatal("client without account ID should fail")
	}
	if _, err := NewClient(nil, "account-a").Acquire(context.Background()); err == nil {
		t.Fatal("client without provider should fail")
	}
}
