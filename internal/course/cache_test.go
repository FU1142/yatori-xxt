package course

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func TestContextCourseDetailReusesCatalogAndCachesResult(t *testing.T) {
	service := NewService(
		func(config.User) ([]aggregation.Course, error) {
			return nil, errors.New("legacy course puller should not be called")
		},
		func(config.User, string) (*Detail, error) {
			return nil, errors.New("legacy detail puller should not be called")
		},
	)
	var catalogCalls atomic.Int64
	var detailCalls atomic.Int64
	service.SetContextPullers(
		func(context.Context, config.User) ([]aggregation.Course, error) {
			catalogCalls.Add(1)
			return []aggregation.Course{{Key: "class-1", CourseID: "course-1", CourseName: "课程 A"}}, nil
		},
		func(_ context.Context, _ config.User, selected aggregation.Course) (*Detail, error) {
			detailCalls.Add(1)
			return &Detail{Course: selected}, nil
		},
	)

	for range 2 {
		detail, err := service.PullCourseDetailContext(context.Background(), "account-1", config.User{}, "class-1")
		if err != nil {
			t.Fatalf("pull detail: %v", err)
		}
		if detail.Course.CourseID != "course-1" {
			t.Fatalf("course id = %q, want course-1", detail.Course.CourseID)
		}
	}
	if catalogCalls.Load() != 1 || detailCalls.Load() != 1 {
		t.Fatalf("calls catalog/detail = %d/%d, want 1/1", catalogCalls.Load(), detailCalls.Load())
	}
}

func TestIncompleteCourseDetailIsNotCached(t *testing.T) {
	service := NewService(nil, nil)
	service.SetWarm(false)
	var detailCalls atomic.Int64
	service.SetContextPullers(
		func(context.Context, config.User) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "class-1"}}, nil
		},
		func(context.Context, config.User, aggregation.Course) (*Detail, error) {
			call := detailCalls.Add(1)
			return &Detail{Course: aggregation.Course{Key: "class-1"}, Incomplete: call == 1}, nil
		},
	)

	for range 3 {
		if _, err := service.PullCourseDetailContext(context.Background(), "account-1", config.User{}, "class-1"); err != nil {
			t.Fatalf("pull detail: %v", err)
		}
	}
	if detailCalls.Load() != 2 {
		t.Fatalf("detail calls = %d, want 2", detailCalls.Load())
	}
}

func TestCourseDetailWithMissingTaskPointsIsNotCached(t *testing.T) {
	service := NewService(nil, nil)
	var detailCalls atomic.Int64
	service.SetContextPullers(
		func(context.Context, config.User) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "class-1", JobCount: 1}}, nil
		},
		func(context.Context, config.User, aggregation.Course) (*Detail, error) {
			call := detailCalls.Add(1)
			detail := &Detail{Course: aggregation.Course{Key: "class-1", JobCount: 1}}
			if call > 1 {
				detail.TaskPoints = []TaskPoint{{ID: "point-1"}}
			}
			return detail, nil
		},
	)

	for range 3 {
		if _, err := service.PullCourseDetailContext(context.Background(), "account-1", config.User{}, "class-1"); err != nil {
			t.Fatalf("pull detail: %v", err)
		}
	}
	if detailCalls.Load() != 2 {
		t.Fatalf("detail calls = %d, want 2", detailCalls.Load())
	}
}

func TestCatalogRefreshDoesNotInheritLeaderCancellation(t *testing.T) {
	service := NewService(nil, nil)
	service.SetWarm(false)
	started := make(chan struct{})
	release := make(chan struct{})
	service.SetContextPullers(func(ctx context.Context, _ config.User) ([]aggregation.Course, error) {
		close(started)
		select {
		case <-release:
			return []aggregation.Course{{Key: "class-1"}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, nil)

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderResult := make(chan error, 1)
	go func() {
		_, err := service.PullCoursesContext(leaderCtx, "account-1", config.User{})
		leaderResult <- err
	}()
	<-started
	followerResult := make(chan error, 1)
	go func() {
		_, err := service.PullCoursesContext(context.Background(), "account-1", config.User{})
		followerResult <- err
	}()
	cancelLeader()
	if err := <-leaderResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader error = %v, want canceled", err)
	}
	close(release)
	if err := <-followerResult; err != nil {
		t.Fatalf("follower error = %v, want success", err)
	}
}

func TestRunWithTimeoutMapsDeadlineToRemoteTimeout(t *testing.T) {
	err := runWithTimeout(context.Background(), 10*time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, ErrRemoteTimeout) {
		t.Fatalf("error = %v, want remote timeout", err)
	}
}

func TestExpiredCourseDetailIsRefetched(t *testing.T) {
	service := NewService(nil, nil)
	now := time.Now()
	service.ConfigureCache(time.Hour, time.Minute, true, func() time.Time { return now })
	key := courseDetailCacheKey("account", "class")
	service.storeCourseDetail("account", key, &Detail{Course: aggregation.Course{CourseName: "旧数据"}}, 0)
	now = now.Add(time.Minute)
	service.SetDetailer(func(config.User, string) (*Detail, error) {
		return &Detail{Course: aggregation.Course{CourseName: "新数据"}}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	detail, err := service.PullCourseDetailContext(ctx, "account", config.User{}, "class")
	if err != nil || detail.Course.CourseName != "新数据" {
		t.Fatalf("refetched detail = %+v, err = %v", detail, err)
	}
}

func TestExpiredCourseDetailIsRemoved(t *testing.T) {
	service := NewService(nil, nil)
	now := time.Now()
	service.ConfigureCache(time.Hour, time.Minute, true, func() time.Time { return now })
	key := courseDetailCacheKey("account", "class")
	service.storeCourseDetail("account", key, &Detail{}, 0)
	now = now.Add(time.Minute)
	if _, ok := service.cachedCourseDetail(key); ok {
		t.Fatal("expired detail served as fresh")
	}
	service.detailMu.Lock()
	_, ok := service.detailCache.entries[key]
	service.detailMu.Unlock()
	if ok {
		t.Fatal("expired detail remained cached")
	}
}
