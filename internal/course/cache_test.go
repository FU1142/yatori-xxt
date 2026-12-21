package course

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func TestCatalogAndDetailRefreshByAccount(t *testing.T) {
	s := NewService(nil)
	catalogs, details := 0, 0
	s.catalog = func(ctx context.Context, user string) (CatalogResult, error) {
		catalogs++
		return CatalogResult{Courses: []aggregation.Course{{Key: "class", CourseName: user}}}, nil
	}
	s.detail = func(ctx context.Context, user string, c aggregation.Course) (*Detail, error) {
		details++
		return &Detail{Course: c, Works: []aggregation.Work{{Params: map[string]string{"key": user}}}}, nil
	}
	check := func(id string) {
		t.Helper()
		user := id
		result, err := s.Catalog(t.Context(), user)
		if err != nil || len(result.Courses) != 1 || result.Courses[0].CourseName != id {
			t.Fatalf("catalog: %+v, %v", result, err)
		}
		d, err := s.Detail(t.Context(), user, result.Courses[0])
		if err != nil || d.Course.CourseName != id || d.Works[0].Params["key"] != id {
			t.Fatalf("detail: %+v, %v", d, err)
		}
		d.Works[0].Params["key"] = "mutated"
		result.Courses[0].CourseName = "mutated"
	}
	check("a")
	check("b")
	check("a")
	if catalogs != 2 || details != 2 {
		t.Fatalf("calls %d/%d", catalogs, details)
	}
	s.Invalidate("a")
	check("b")
	if catalogs != 2 || details != 2 {
		t.Fatal("other account invalidated")
	}
	check("a")
	if catalogs != 3 || details != 3 {
		t.Fatalf("calls after refresh %d/%d", catalogs, details)
	}
}

func TestIncompleteDetailNotCached(t *testing.T) {
	for _, partial := range []*Detail{{Incomplete: true}, {TaskPointsIncomplete: true}, {Course: aggregation.Course{JobCount: 1}}} {
		s := NewService(nil)
		calls := 0
		s.detail = func(context.Context, string, aggregation.Course) (*Detail, error) {
			calls++
			if calls == 1 {
				return partial, nil
			}
			return &Detail{TaskPoints: []TaskPoint{{ID: "point"}}}, nil
		}
		for range 3 {
			if _, err := s.Detail(t.Context(), "a", aggregation.Course{Key: "class"}); err != nil {
				t.Fatal(err)
			}
		}
		if calls != 2 {
			t.Fatalf("calls=%d for %+v", calls, partial)
		}
	}
}

func TestInvalidateDuringCatalogFetch(t *testing.T) {
	s := NewService(nil)
	started, release := make(chan struct{}), make(chan struct{})
	calls := 0
	s.catalog = func(context.Context, string) (CatalogResult, error) {
		calls++
		if calls == 1 {
			close(started)
			<-release
			return CatalogResult{Courses: []aggregation.Course{{Key: "old"}}}, nil
		}
		return CatalogResult{Courses: []aggregation.Course{{Key: "new"}}}, nil
	}
	user := "a"
	done := make(chan error, 1)
	go func() { _, err := s.Catalog(t.Context(), user); done <- err }()
	<-started
	s.Invalidate(user)
	if _, err := s.Catalog(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := s.Catalog(t.Context(), user)
	if err != nil || got.Courses[0].Key != "new" || calls != 2 {
		t.Fatalf("catalog=%+v calls=%d err=%v", got, calls, err)
	}
}

func TestCatalogCancellationAndFailureDoNotPoisonCache(t *testing.T) {
	s := NewService(nil)
	failure := errors.New("请求失败")
	calls := 0
	s.catalog = func(ctx context.Context, user string) (CatalogResult, error) {
		calls++
		if calls == 1 {
			return CatalogResult{}, failure
		}
		return CatalogResult{}, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	user := "a"
	if _, err := s.Catalog(ctx, user); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation %v", err)
	}
	if _, err := s.Catalog(t.Context(), user); !errors.Is(err, failure) {
		t.Fatalf("failure %v", err)
	}
	if _, err := s.Catalog(t.Context(), user); err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestRunWithTimeoutMapsDeadlineToRemoteTimeout(t *testing.T) {
	err := runWithTimeout(context.Background(), 10*time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, xxt.ErrRemoteTimeout) {
		t.Fatalf("error = %v, want remote timeout", err)
	}
}
