package course

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestConcurrentDocumentScanBoundsWorkersAndReusesSessions(t *testing.T) {
	original := chapterFetchCardsForDocuments
	t.Cleanup(func() { chapterFetchCardsForDocuments = original })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{}, 20)
	release := make(chan struct{})
	var current atomic.Int64
	var maximum atomic.Int64
	var fetches atomic.Int64
	var acquisitions atomic.Int64
	chapterFetchCardsForDocuments = func(ctx context.Context, _ *xuexitongApi.Session, _ []int, _, _ int) ([]aggregation.Card, error) {
		fetches.Add(1)
		value := current.Add(1)
		defer current.Add(-1)
		for {
			previous := maximum.Load()
			if value <= previous || maximum.CompareAndSwap(previous, value) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	chapters, nodes := documentScanChapters(20)
	done := make(chan error, 1)
	go func() {
		_, _, _, err, _ := collectXXTDocumentsConcurrent(ctx, func(context.Context) (*xuexitongApi.Session, error) {
			acquisitions.Add(1)
			return &xuexitongApi.Session{}, nil
		}, &aggregation.Course{}, chapters, nodes, 2)
		done <- err
	}()
	for range 4 {
		select {
		case <-started:
		case <-ctx.Done():
			<-done
			t.Fatal("scan did not start four concurrent workers")
		}
	}
	close(release)
	err := <-done
	if err != nil {
		t.Fatalf("scan documents: %v", err)
	}
	if maximum.Load() != 4 || acquisitions.Load() != 4 || fetches.Load() != int64(len(nodes)) {
		t.Fatalf("maximum concurrency/acquisitions/fetches = %d/%d/%d, want 4/4/%d", maximum.Load(), acquisitions.Load(), fetches.Load(), len(nodes))
	}
}

func documentScanChapters(count int) (aggregation.ChapterList, []int) {
	chapters := aggregation.ChapterList{Knowledge: make([]aggregation.KnowledgeItem, count)}
	nodes := make([]int, count)
	for index := range count {
		nodes[index] = index + 1
		chapters.Knowledge[index] = aggregation.KnowledgeItem{ID: index + 1}
	}
	return chapters, nodes
}

func TestChapterCardScanDoesNotRetryPermanentFailures(t *testing.T) {
	original := chapterFetchCardsForDocuments
	t.Cleanup(func() { chapterFetchCardsForDocuments = original })
	for _, failure := range []error{
		errors.New("拉取章节卡片失败: 触发验证码"),
		&chapterCardsHTTPError{StatusCode: 401},
		&chapterCardsHTTPError{StatusCode: 403},
		&chapterCardsHTTPError{StatusCode: 429},
		errors.New("解析章节卡片失败"),
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			var calls atomic.Int32
			chapterFetchCardsForDocuments = func(context.Context, *xuexitongApi.Session, []int, int, int) ([]aggregation.Card, error) {
				calls.Add(1)
				return nil, failure
			}
			chapters, nodes := documentScanChapters(1)
			_, _, _, err, incomplete := collectXXTDocumentsConcurrent(context.Background(), func(context.Context) (*xuexitongApi.Session, error) {
				return &xuexitongApi.Session{}, nil
			}, &aggregation.Course{}, chapters, nodes, 1)
			if !errors.Is(err, failure) || !incomplete || calls.Load() != 1 {
				t.Fatalf("error=%v incomplete=%t calls=%d, want original failure and one call", err, incomplete, calls.Load())
			}
		})
	}
}

func TestSuccessfulChaptersSurvivePartialDetailFailure(t *testing.T) {
	original := chapterFetchCardsForDocuments
	t.Cleanup(func() { chapterFetchCardsForDocuments = original })
	var first, second atomic.Int32
	chapterFetchCardsForDocuments = func(_ context.Context, _ *xuexitongApi.Session, nodes []int, index, _ int) ([]aggregation.Card, error) {
		if nodes[index] == 10 {
			first.Add(1)
		} else if second.Add(1) == 1 {
			return nil, errors.New("触发验证码")
		}
		return []aggregation.Card{{Description: `<iframe module="insertvideo" data='{"name":"视频","jobid":"job"}'></iframe>`}}, nil
	}
	service := NewService(nil, nil)
	service.SetContextPullers(
		func(context.Context, config.User) ([]aggregation.Course, error) {
			return []aggregation.Course{{Key: "1", CourseID: "100", CourseName: "高等数学"}}, nil
		},
		func(ctx context.Context, _ config.User, selected aggregation.Course) (*Detail, error) {
			detail := &Detail{
				Course: selected,
				Chapters: aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{
					{ID: 10, Label: "1.1", Name: "第一章"},
					{ID: 20, Label: "1.2", Name: "第二章"},
				}},
			}
			_, points, _, scanErr, incomplete := collectXXTDocumentsConcurrent(ctx, func(context.Context) (*xuexitongApi.Session, error) {
				return &xuexitongApi.Session{}, nil
			}, &selected, detail.Chapters, []int{10, 20}, 100)
			detail.TaskPoints = points
			detail.TaskPointsIncomplete = incomplete
			detail.Incomplete = incomplete || scanErr != nil
			return detail, nil
		},
	)
	partial, err := service.PullCourseDetailContext(context.Background(), "account", config.User{}, "1")
	if err != nil || !partial.Incomplete || len(partial.TaskPoints) != 1 {
		t.Fatalf("first detail = %+v, err = %v", partial, err)
	}
	complete, err := service.PullCourseDetailContext(context.Background(), "account", config.User{}, "1")
	if err != nil || complete.Incomplete || len(complete.TaskPoints) != 2 || first.Load() != 1 || second.Load() != 2 {
		t.Fatalf("second detail = %+v, err = %v, calls = %d/%d", complete, err, first.Load(), second.Load())
	}
}
