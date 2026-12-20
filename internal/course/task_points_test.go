package course

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestTaskPointsFromCardRootReturnsEveryIframeModule(t *testing.T) {
	chapter := aggregation.KnowledgeItem{ID: 101, Label: "1.1", Name: "绪论"}
	card := aggregation.Card{
		Title: "第一张卡片",
		Description: `<iframe module="insertvideo" data='{"property":{"objectid":"video-secret","name":"%E5%AF%BC%E5%AD%A6%E8%A7%86%E9%A2%91","jobid":"job-video"},"isPassed":true}'></iframe>
			<iframe module="insertdoc" data='{"objectid":"document-secret","name":"讲义.pdf"}'></iframe>
			<iframe module="insertreadV2" data='{"title":"延伸阅读"}'></iframe>
			<iframe module="ballchart" data='{"title":"图表"}'></iframe>`,
	}

	points := taskPointsFromCardRoot(parseCardDescription(card.Description), "class-1", card, chapter, 3)
	if len(points) != 4 {
		t.Fatalf("task points length = %d, want 4", len(points))
	}
	if points[0].Kind != "video" || points[0].Title != "导学视频" || !points[0].IsTaskPoint {
		t.Fatalf("video task point = %#v", points[0])
	}
	if points[0].Completed == nil || !*points[0].Completed {
		t.Fatalf("video completed = %#v, want true", points[0].Completed)
	}
	if points[1].Kind != "document" || points[1].IsTaskPoint {
		t.Fatalf("document resource = %#v", points[1])
	}
	if points[2].Kind != "reading" || !points[2].IsTaskPoint {
		t.Fatalf("reading task point = %#v", points[2])
	}
	if points[3].Kind != "other" || points[3].Module != "ballchart" {
		t.Fatalf("unknown module = %#v", points[3])
	}
	seen := map[string]struct{}{}
	for _, point := range points {
		if point.ID == "" {
			t.Fatal("task point id is empty")
		}
		if _, exists := seen[point.ID]; exists {
			t.Fatalf("duplicate task point id: %s", point.ID)
		}
		seen[point.ID] = struct{}{}
		if point.ChapterID != chapter.ID || point.CardIndex != 3 {
			t.Fatalf("task point position = %#v", point)
		}
	}
}

func TestTaskPointIDMatchesRuntimeIdentity(t *testing.T) {
	chapter := aggregation.KnowledgeItem{ID: 101}
	card := aggregation.Card{Description: `<iframe module="insertvideo" data='{"property":{"objectid":"object-1","jobid":"job-1","name":"视频一"}}'></iframe>`}
	points := taskPointsFromCardRoot(parseCardDescription(card.Description), "class-1", card, chapter, 0)
	if len(points) != 1 || points[0].ID != TaskPointID("class-1", "video", 101, 0, "object-1", "job-1", "视频一") {
		t.Fatalf("task point identity = %+v", points)
	}
}

func TestConcurrentCardScanRetriesFailedChapter(t *testing.T) {
	original := chapterFetchCardsForDocuments
	originalDelay := chapterCardRetryDelay
	t.Cleanup(func() { chapterFetchCardsForDocuments = original })
	t.Cleanup(func() { chapterCardRetryDelay = originalDelay })
	chapterCardRetryDelay = 0
	var calls atomic.Int32
	chapterFetchCardsForDocuments = func(context.Context, *xuexitongApi.Session, []int, int, int) ([]aggregation.Card, error) {
		if calls.Add(1) == 1 {
			return nil, &chapterCardsHTTPError{StatusCode: 202}
		}
		return []aggregation.Card{{Description: `<iframe module="work" data='{"jobid":"job-1"}'></iframe>`}}, nil
	}
	chapters := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 8}}}
	_, points, _, err, incomplete := collectXXTDocumentsConcurrent(context.Background(), func(context.Context) (*xuexitongApi.Session, error) {
		return &xuexitongApi.Session{}, nil
	}, &aggregation.Course{}, chapters, []int{8}, 2)
	if err != nil || incomplete {
		t.Fatalf("scan result err=%v incomplete=%t", err, incomplete)
	}
	if calls.Load() != 2 || len(points) != 1 || !points[0].IsTaskPoint {
		t.Fatalf("calls=%d points=%#v", calls.Load(), points)
	}
}

func TestConcurrentCardScanIncludesTaskPoints(t *testing.T) {
	original := chapterFetchCardsForDocuments
	t.Cleanup(func() { chapterFetchCardsForDocuments = original })
	chapterFetchCardsForDocuments = func(context.Context, *xuexitongApi.Session, []int, int, int) ([]aggregation.Card, error) {
		return []aggregation.Card{{
			KnowledgeID: 8,
			Description: `<iframe module="insertvideo" data='{"name":"课程视频","jobid":"job-1"}'></iframe>`,
		}}, nil
	}
	chapters := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 8, Label: "2.1", Name: "第二章"}}}
	documents, points, readCount, err, incomplete := collectXXTDocumentsConcurrent(context.Background(), func(context.Context) (*xuexitongApi.Session, error) {
		return &xuexitongApi.Session{}, nil
	}, &aggregation.Course{}, chapters, []int{8}, 2)
	if err != nil || incomplete {
		t.Fatalf("scan result err=%v incomplete=%t", err, incomplete)
	}
	if len(documents) != 0 || readCount != 0 || len(points) != 1 || points[0].Title != "课程视频" {
		t.Fatalf("documents=%#v points=%#v readCount=%d", documents, points, readCount)
	}
}

func TestTaskPointsFromCardRootOmitsUnverifiedCompletion(t *testing.T) {
	card := aggregation.Card{
		Description: `<iframe module="insertvideo" data='{"name":"视频"}'></iframe>`,
	}
	points := taskPointsFromCardRoot(parseCardDescription(card.Description), "class-1", card, aggregation.KnowledgeItem{ID: 1}, 0)
	if len(points) != 1 || points[0].Completed != nil {
		t.Fatalf("task points = %#v, want completion omitted", points)
	}
}
