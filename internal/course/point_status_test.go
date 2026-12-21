package course

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"testing"
)

func TestDecodeChapterPointStatusAcceptsStringWrappedPoint(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":"{\"clickcount\":1,\"finishcount\":2,\"totalcount\":3,\"openlock\":0,\"unfinishcount\":1}"}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	point := got["123"]
	if point.FinishCount != 2 || point.TotalCount != 3 || point.UnFinishCount != 1 {
		t.Fatalf("decodeChapterPointStatus() = %+v, want parsed point", point)
	}
}

func TestDecodeChapterPointStatusSkipsEmptyStringPoint(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":"","124":{"finishcount":1,"totalcount":1},"125":"未开放","126":null}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	if _, ok := got["123"]; ok {
		t.Fatal("decodeChapterPointStatus() kept empty string point")
	}
	if _, ok := got["125"]; ok {
		t.Fatal("decodeChapterPointStatus() kept plain string point")
	}
	if _, ok := got["126"]; ok {
		t.Fatal("decodeChapterPointStatus() kept null point")
	}
	if got["124"].FinishCount != 1 {
		t.Fatalf("decodeChapterPointStatus() = %+v, want object point", got["124"])
	}
}

func TestDecodeChapterPointStatusAcceptsEmptyObject(t *testing.T) {
	got, err := decodeChapterPointStatus(`{"123":{}}`)
	if err != nil {
		t.Fatalf("decodeChapterPointStatus() error = %v", err)
	}
	if _, ok := got["123"]; !ok {
		t.Fatal("decodeChapterPointStatus() skipped empty object, want zero-value point")
	}
}

func TestApplyChapterPointStatusUsesUnfinishedWhenTotalMissing(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123}},
	}
	points := map[string]chapterPointStatus{
		"123": {FinishCount: 1, TotalCount: 0, UnFinishCount: 2},
	}

	applyChapterPointStatus(&chapters, points)
	got := chapters.Knowledge[0]
	if got.PointTotal != 3 || got.PointFinished != 1 {
		t.Fatalf("applyChapterPointStatus() = total %d finished %d, want 3/1", got.PointTotal, got.PointFinished)
	}
}

func TestApplyChapterPointStatusDoesNotMarkEqualFinishedAndUnfinishedAsComplete(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123}},
	}
	points := map[string]chapterPointStatus{
		"123": {FinishCount: 1, UnFinishCount: 1},
	}

	applyChapterPointStatus(&chapters, points)
	got := chapters.Knowledge[0]
	if got.PointTotal != 2 || got.PointFinished != 1 {
		t.Fatalf("applyChapterPointStatus() = total %d finished %d, want 2/1", got.PointTotal, got.PointFinished)
	}
}

func TestApplyChapterPointStatusKeepsMissingNodeUntouched(t *testing.T) {
	chapters := aggregation.ChapterList{
		Knowledge: []aggregation.KnowledgeItem{{ID: 123, PointTotal: 5, PointFinished: 4}},
	}

	applyChapterPointStatus(&chapters, map[string]chapterPointStatus{})
	got := chapters.Knowledge[0]
	if got.PointTotal != 5 || got.PointFinished != 4 {
		t.Fatalf("applyChapterPointStatus() changed missing node to %d/%d, want 5/4", got.PointTotal, got.PointFinished)
	}
}
