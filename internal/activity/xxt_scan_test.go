package activity

import (
	"context"
	"errors"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"strings"
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestDefaultScanNodeBuildsRunnableVideoUnit(t *testing.T) {
	restoreScanActions(t)
	chapterFetchCardsAction = func(remoteSession *xuexitongApi.Session, chapters *aggregation.ChapterList, nodes []int, index, courseID, classID, cpi int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		return nil, nil, nil
	}
	parsePointsAction = func([]xuexitongApi.Point) ([]xuexitongApi.VideoPoint, []xuexitongApi.WorkPoint, []xuexitongApi.DocumentPoint, []xuexitongApi.HyperlinkPoint, []xuexitongApi.LivePoint, []xuexitongApi.BBSPoint) {
		return []xuexitongApi.VideoPoint{
			{
				CardIndex:   0,
				KnowledgeID: 101,
				ObjectID:    "object-1",
				JobID:       "job-1",
				Title:       "视频一",
				Duration:    60,
				Type:        xuexitongApi.Video,
				IsSet:       true,
			},
		}, nil, nil, nil, nil, nil
	}

	act := &XXTActivity{}
	course := &aggregation.Course{Key: "course-key", CourseID: "260611988", CourseName: "课程A", Cpi: 484487355}
	action := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 101, Label: "1.1", Name: "绪论"}}}

	units, scanErr := act.scanNode(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, course, action, []int{101}, 0, 139484918, 260611988)
	if scanErr != nil {
		t.Fatal(scanErr)
	}
	if len(units) != 1 {
		t.Fatalf("len(units) = %d, want 1", len(units))
	}
	if units[0].Meta.ItemID != coursepkg.TaskPointID(course.Key, "video", 101, 0, "object-1", "job-1", "视频一") {
		t.Fatalf("unit key = %q", units[0].Meta.ItemID)
	}
	if units[0].Meta.Kind != "视频" || units[0].Meta.KnowledgeName != "绪论" {
		t.Fatalf("unit meta = %+v, want chapter video meta", units[0].Meta)
	}
}

func TestDefaultScanNodeBuildsDocumentsBeforeAttachmentDetection(t *testing.T) {
	restoreScanActions(t)
	chapterFetchCardsAction = func(remoteSession *xuexitongApi.Session, chapters *aggregation.ChapterList, nodes []int, index, courseID, classID, cpi int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		return nil, nil, nil
	}
	parsePointsAction = func([]xuexitongApi.Point) ([]xuexitongApi.VideoPoint, []xuexitongApi.WorkPoint, []xuexitongApi.DocumentPoint, []xuexitongApi.HyperlinkPoint, []xuexitongApi.LivePoint, []xuexitongApi.BBSPoint) {
		return nil, nil, []xuexitongApi.DocumentPoint{
			{CardIndex: 0, KnowledgeID: 101, JobID: "read-job", Type: xuexitongApi.InsertReadV2, IsJob: false},
			{CardIndex: 0, KnowledgeID: 101, ObjectID: "normal-object", JobID: "normal-job", Type: xuexitongApi.Document, IsJob: false},
		}, nil, nil, nil
	}
	pageMobileChapterCardAction = func(_ context.Context, remoteSession *xuexitongApi.Session, classID, courseID, knowledgeID, cardIndex, cpi int) (interface{}, string, error) {
		return documentCardForScan(), "", nil
	}

	act := &XXTActivity{Batch: config.Batch{}}
	course := &aggregation.Course{Key: "course-key", CourseID: "260611988", CourseName: "课程A", Cpi: 484487355}
	action := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 101, Label: "1.1", Name: "绪论"}}}
	units, scanErr := act.scanNode(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, course, action, []int{101}, 0, 139484918, 260611988)
	if scanErr != nil {
		t.Fatal(scanErr)
	}
	if len(units) != 2 {
		t.Fatalf("got %d documents", len(units))
	}
}

func TestRunDocumentTaskUsesCoreDocumentDispatcher(t *testing.T) {
	restoreScanActions(t)
	oldExecuteDocument := executeDocumentAction
	t.Cleanup(func() { executeDocumentAction = oldExecuteDocument })
	pageMobileChapterCardAction = func(context.Context, *xuexitongApi.Session, int, int, int, int, int) (interface{}, string, error) {
		return documentCardForScan(), "", nil
	}
	var submitted bool
	executeDocumentAction = func(_ context.Context, _ *xuexitongApi.Session, dto *xuexitongApi.DocumentPoint) (string, error) {
		submitted = dto.Type == xuexitongApi.InsertReadV2 && dto.IsJob && dto.Jtoken == "token-read"
		return `{"status":true}`, nil
	}

	act := &XXTActivity{}
	err := act.runDocumentTask(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, taskMeta{}, aggregation.Course{}, aggregation.KnowledgeItem{}, xuexitongApi.DocumentPoint{
		CardIndex: 0, KnowledgeID: 101, JobID: "read-job", Type: xuexitongApi.InsertReadV2,
	}, 1, 2)
	if err != nil || !submitted {
		t.Fatalf("runDocumentTask() error=%v submitted=%t", err, submitted)
	}
}

func TestDefaultScanNodeMarksBlockedChapter(t *testing.T) {
	restoreScanActions(t)
	chapterFetchCardsAction = func(remoteSession *xuexitongApi.Session, chapters *aggregation.ChapterList, nodes []int, index, courseID, classID, cpi int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		return nil, nil, errors.New("章节未开放")
	}

	act := &XXTActivity{}
	course := &aggregation.Course{Key: "course-key", CourseID: "260611988", CourseName: "课程A", Cpi: 484487355}
	action := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 101, Label: "1.1", Name: "绪论"}}}

	units, scanErr := act.scanNode(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, course, action, []int{101}, 0, 139484918, 260611988)
	if scanErr == nil || !strings.Contains(scanErr.Error(), "章节未开放") {
		t.Fatalf("error=%v", scanErr)
	}
	if len(units) != 0 {
		t.Fatalf("len(units) = %d, want 0", len(units))
	}
}

func TestChapterWorkScanKeepsTaskKindBoundaryAndItemID(t *testing.T) {
	restoreScanActions(t)
	chapterFetchCardsAction = func(*xuexitongApi.Session, *aggregation.ChapterList, []int, int, int, int, int) ([]aggregation.Card, []xuexitongApi.Point, error) {
		return nil, nil, nil
	}
	parsePointsAction = func([]xuexitongApi.Point) ([]xuexitongApi.VideoPoint, []xuexitongApi.WorkPoint, []xuexitongApi.DocumentPoint, []xuexitongApi.HyperlinkPoint, []xuexitongApi.LivePoint, []xuexitongApi.BBSPoint) {
		return nil, []xuexitongApi.WorkPoint{{CardIndex: 0, KnowledgeID: 101, WorkID: "work-1"}}, nil, nil, nil, nil
	}
	course := &aggregation.Course{Key: "course-key", CourseID: "260", Cpi: 484}
	chapters := aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 101, Name: "绪论"}}}
	for _, kind := range []string{config.TaskKindTaskPoints, config.TaskKindWorks} {
		t.Run(kind, func(t *testing.T) {
			activity := &XXTActivity{Batch: config.Batch{Kind: kind}}
			units, scanErr := activity.scanNode(context.Background(), &workerSession{remoteSession: &xuexitongApi.Session{}}, course, chapters, []int{101}, 0, 139, 260)
			if scanErr != nil {
				t.Fatal(scanErr)
			}
			if kind == config.TaskKindWorks {
				if len(units) != 0 {
					t.Fatalf("standalone works emitted chapter tests: %+v", units)
				}
				return
			}
			if len(units) != 1 || units[0].Meta.Kind != "章节测试" || units[0].Meta.ItemID != coursepkg.TaskPointID(course.Key, "chapter_test", 101, 0, "", "work-1", "") {
				t.Fatalf("chapter units=%+v", units)
			}
		})
	}
}

func restoreScanActions(t *testing.T) {
	t.Helper()
	oldChapterFetchCardsAction := chapterFetchCardsAction
	oldPageMobileChapterCardAction := pageMobileChapterCardAction
	oldParsePointsAction := parsePointsAction
	t.Cleanup(func() {
		chapterFetchCardsAction = oldChapterFetchCardsAction
		pageMobileChapterCardAction = oldPageMobileChapterCardAction
		parsePointsAction = oldParsePointsAction
	})
}

func videoCardForScan(objectID string, jobID string, isJob bool) map[string]interface{} {
	card := map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"otherInfo": "dtoken&unused=1",
				"isPassed":  !isJob,
				"job":       isJob,
				"property": map[string]interface{}{
					"objectid": objectID,
					"jobid":    jobID,
					"rt":       0.9,
				},
			},
		},
		"defaults": map[string]interface{}{
			"fid":    "123",
			"userid": "456",
		},
	}
	if !isJob {
		card["attachments"].([]interface{})[0].(map[string]interface{})["property"].(map[string]interface{})["_jobid"] = ""
	}
	return card
}

func documentCardForScan() map[string]interface{} {
	return map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"type":   "read",
				"job":    true,
				"jtoken": "token-read",
				"property": map[string]interface{}{
					"jobid": "read-job",
					"title": "阅读资料",
				},
			},
			map[string]interface{}{
				"type":   "document",
				"job":    true,
				"jtoken": "token-document",
				"property": map[string]interface{}{
					"jobid":    "normal-job",
					"objectid": "normal-object",
					"name":     "普通文档",
				},
			},
		},
	}
}
