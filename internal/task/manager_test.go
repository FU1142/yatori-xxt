package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"

	"gorm.io/gorm"
)

type CourseDetail = course.Detail

func TestUnitExecutionCheckpointPersistsAndClears(t *testing.T) {
	db := newManagerTestDB(t)
	if err := db.Create(&model.TaskPO{
		ID: "task-checkpoint", AccountID: "account-1",
		Status: model.TaskStatusRunning, ConfigSnapshotJSON: "{}",
	}).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	manager := &Manager{db: db}
	checkpoint := activity.UnitExecutionCheckpoint{
		UnitID: "exam-1", Kind: "exam", Stage: "submitting", AnswerID: "answer-1",
		QuestionIndex: 2, PendingWrite: true, LastConfirmedQuestion: 1, HasConfirmedQuestion: true,
	}
	if err := manager.saveUnitExecutionCheckpoint("task-checkpoint", checkpoint); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	var task model.TaskPO
	if err := db.First(&task, "id = ?", "task-checkpoint").Error; err != nil {
		t.Fatalf("read task: %v", err)
	}
	var checkpoints map[string]activity.UnitExecutionCheckpoint
	if err := json.Unmarshal([]byte(task.UnitCheckpointJSON), &checkpoints); err != nil {
		t.Fatalf("decode checkpoint: %v", err)
	}
	if got := checkpoints[checkpoint.UnitID]; got != checkpoint {
		t.Fatalf("persisted checkpoint = %+v, want %+v", got, checkpoint)
	}
	if err := manager.clearUnitExecutionCheckpoint("task-checkpoint", checkpoint.UnitID); err != nil {
		t.Fatalf("clear checkpoint: %v", err)
	}
	if err := db.First(&task, "id = ?", "task-checkpoint").Error; err != nil {
		t.Fatalf("read cleared task: %v", err)
	}
	if task.UnitCheckpointJSON != "{}" {
		t.Fatalf("cleared checkpoint JSON = %q, want empty object", task.UnitCheckpointJSON)
	}
}

func TestFallbackTaskCourseSelectionKeepsIDsInternal(t *testing.T) {
	selection := fallbackTaskCourseSelection(config.User{CoursesCustom: config.CoursesCustom{
		IncludeCourses: []string{"151326593", "大学英语"},
		CoursesSettings: []config.CoursesSettings{
			{ClassID: "156985943"},
			{ClassID: "class-1", Name: "大学物理"},
		},
	}})

	if _, ok := selection.keys["151326593"]; !ok {
		t.Fatal("numeric course ID was not kept for internal selection")
	}
	if _, ok := selection.keys["156985943"]; !ok {
		t.Fatal("configured class ID was not kept for internal selection")
	}
	if got := selection.CourseNames(); !reflect.DeepEqual(got, []string{"大学物理", "大学英语"}) {
		t.Fatalf("course names = %#v", got)
	}
}

func newManagerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(storage.SQLite(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.TaskPO{}, &model.TaskPointCompletionPO{}); err != nil {
		t.Fatalf("migrate task: %v", err)
	}
	return db
}

func TestFinishKeepsCourseNamesWithoutRuntimeHandle(t *testing.T) {
	db := newManagerTestDB(t)
	task := model.TaskPO{
		ID:                 "task-1",
		AccountID:          "account-1",
		Status:             model.TaskStatusRunning,
		AutoResume:         true,
		ConfigSnapshotJSON: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 10))
	manager.handles[task.ID] = &TaskHandle{courses: taskCourseSelection{names: map[string]string{
		"class-1": "大学物理",
	}}}
	if got := manager.TaskCourseNames(task); !reflect.DeepEqual(got, []string{"大学物理"}) {
		t.Fatalf("runtime course names = %#v", got)
	}

	snapshot, err := json.Marshal(config.User{CoursesCustom: config.CoursesCustom{
		IncludeCourses:  []string{"class-1", "大学英语"},
		CoursesSettings: []config.CoursesSettings{{ClassID: "class-1", Name: "大学物理"}},
	}})
	if err != nil {
		t.Fatalf("encode snapshot: %v", err)
	}
	if err := db.Model(&model.TaskPO{}).Where("id = ?", task.ID).Update("config_snapshot_json", string(snapshot)).Error; err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	if err := db.First(&task, "id = ?", task.ID).Error; err != nil {
		t.Fatalf("reload task: %v", err)
	}
	restarted := NewManager(db, NewLogHub(t.TempDir(), 10))
	if got := restarted.TaskCourseNames(task); len(got) != 2 || got[0] != "大学物理" || got[1] != "大学英语" {
		t.Fatalf("courses from persisted snapshot = %#v", got)
	}
}

func TestFinishDeletesStoppedTaskAndCompletions(t *testing.T) {
	db := newManagerTestDB(t)
	task := model.TaskPO{
		ID:                 "user-stopped",
		AccountID:          "account-1",
		Status:             model.TaskStatusStopping,
		ManuallyStopped:    true,
		ConfigSnapshotJSON: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := db.Create(&model.TaskPointCompletionPO{TaskID: task.ID, PointHash: "point-1"}).Error; err != nil {
		t.Fatalf("create task completion: %v", err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 10))
	manager.Progress().Update(task.ID, activity.ProgressUpdate{TotalUnits: 4, CompletedUnits: 2})

	if err := manager.finish(task.ID, model.TaskStatusStopped, ""); err != nil {
		t.Fatalf("finish task: %v", err)
	}
	if err := db.First(&model.TaskPO{}, "id = ?", task.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("task record still exists or query failed: %v", err)
	}
	var completions int64
	if err := db.Model(&model.TaskPointCompletionPO{}).Where("task_id = ?", task.ID).Count(&completions).Error; err != nil {
		t.Fatalf("count task completions: %v", err)
	}
	if completions != 0 {
		t.Fatalf("task completions = %d, want 0", completions)
	}
}

func TestFinishReportsStatePersistenceFailure(t *testing.T) {
	db := newManagerTestDB(t)
	task := model.TaskPO{ID: "task-1", Status: model.TaskStatusRunning, ConfigSnapshotJSON: "{}"}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := db.Exec(`CREATE TRIGGER reject_task_update BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT, 'forced update failure'); END`).Error; err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 10))

	if err := manager.finish(task.ID, model.TaskStatusSuccess, ""); err == nil {
		t.Fatal("finish should report state persistence failure")
	}
	var stored model.TaskPO
	if err := db.First(&stored, "id = ?", task.ID).Error; err != nil {
		t.Fatalf("load task: %v", err)
	}
	if stored.Status != model.TaskStatusRunning {
		t.Fatalf("stored status = %q, want running", stored.Status)
	}
}

func TestStopTaskDoesNotCancelWhenStatePersistenceFails(t *testing.T) {
	db := newManagerTestDB(t)
	task := model.TaskPO{ID: "task-1", Status: model.TaskStatusRunning}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := db.Exec(`CREATE TRIGGER reject_task_update BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT, 'forced update failure'); END`).Error; err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 10))
	ctx, cancel := context.WithCancel(context.Background())
	manager.handles[task.ID] = &TaskHandle{cancel: cancel}

	if err := manager.StopTask(task.ID); err == nil {
		t.Fatal("stop should report state persistence failure")
	}
	if err := ctx.Err(); err != nil {
		t.Fatalf("task context canceled after failed persistence: %v", err)
	}
	var stored model.TaskPO
	if err := db.First(&stored, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ManuallyStopped || stored.Status != model.TaskStatusRunning {
		t.Fatalf("failed stop changed task: %+v", stored)
	}
	cancel()
}

func TestStopTaskRejectsConcurrentCompletedTask(t *testing.T) {
	db := newManagerTestDB(t)
	row := model.TaskPO{ID: "completed", Status: model.TaskStatusSuccess, ConfigSnapshotJSON: "{}"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 10))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.handles[row.ID] = &TaskHandle{cancel: cancel}
	if err := manager.StopTask(row.ID); err == nil {
		t.Fatal("completed task accepted stop")
	}
	if err := db.First(&row, "id = ?", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.ManuallyStopped || row.Status != model.TaskStatusSuccess || ctx.Err() != nil {
		t.Fatalf("completed task changed: %+v", row)
	}
}

func TestStartTaskRejectsInvalidSnapshot(t *testing.T) {
	manager, db, taskID := newDailyLimitTaskManager(t, model.TaskStatusPending, true)
	if err := db.Model(&model.TaskPO{}).Where("id = ?", taskID).Update("config_snapshot_json", "{").Error; err != nil {
		t.Fatal(err)
	}
	if err := manager.StartTask(taskID, false); err == nil {
		t.Fatal("start accepted invalid task snapshot")
	}
	stored := waitForTaskStatus(t, db, taskID, model.TaskStatusFailed)
	if stored.ErrorMessage == "" || stored.StoppedAt == nil {
		t.Fatalf("invalid snapshot failure was not persisted: %+v", stored)
	}
	if len(manager.ProcessingCourses("account-1")) != 0 {
		t.Fatal("invalid snapshot left an active course reservation")
	}
}

func TestStartTaskRejectsRemovedSubmitStrategyBeforeRemoteCalls(t *testing.T) {
	for _, recovering := range []bool{false, true} {
		for _, field := range []string{"workAutoSubmit", "examAutoSubmit"} {
			t.Run(field+"/recovering="+fmt.Sprint(recovering), func(t *testing.T) {
				manager, db, taskID := newDailyLimitTaskManager(t, model.TaskStatusPending, true)
				var row model.TaskPO
				if err := db.First(&row, "id = ?", taskID).Error; err != nil {
					t.Fatal(err)
				}
				user, err := manager.taskConfig(row)
				if err != nil {
					t.Fatal(err)
				}
				if field == "workAutoSubmit" {
					user.CoursesCustom.WorkAutoSubmit = 2
				} else {
					user.CoursesCustom.ExamAutoSubmit = 2
				}
				snapshot, err := json.Marshal(user)
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Model(&row).Update("config_snapshot_json", string(snapshot)).Error; err != nil {
					t.Fatal(err)
				}
				remoteCalls := 0
				manager.CoursePuller = func(config.User) ([]aggregation.Course, error) {
					remoteCalls++
					return nil, nil
				}
				if err := manager.StartTask(taskID, recovering); err == nil || !strings.Contains(err.Error(), field) {
					t.Fatalf("StartTask() = %v, want removed strategy rejection", err)
				}
				stored := waitForTaskStatus(t, db, taskID, model.TaskStatusFailed)
				if !strings.Contains(stored.ErrorMessage, field) || remoteCalls != 0 || len(manager.ProcessingCourses("account-1")) != 0 {
					t.Fatalf("stored=%+v remoteCalls=%d, want rejection before remote work", stored, remoteCalls)
				}
			})
		}
	}
}

func TestPullCoursesUsesAccountCache(t *testing.T) {
	manager := NewManager(nil, nil)
	manager.courseService.SetWarm(false)
	now := time.Date(2026, 6, 21, 10, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	manager.courseService.ConfigureCache(5*time.Minute, 5*time.Minute, false, manager.now)

	pullCalls := 0
	manager.CoursePuller = func(config.User) ([]aggregation.Course, error) {
		pullCalls++
		return []aggregation.Course{{Key: "class-1", CourseName: "课程 A"}}, nil
	}

	user := config.User{Account: "18800000000", Password: "secret"}
	first, err := manager.courseService.PullCourses("account-1", user)
	if err != nil {
		t.Fatalf("first pull: %v", err)
	}
	second, err := manager.courseService.PullCourses("account-1", user)
	if err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if pullCalls != 1 {
		t.Fatalf("pull calls = %d, want 1", pullCalls)
	}
	first[0].CourseName = "被改坏"
	if second[0].CourseName != "课程 A" {
		t.Fatalf("cached course name = %q, want 课程 A", second[0].CourseName)
	}

	now = now.Add(5*time.Minute + time.Second)
	if _, err := manager.courseService.PullCourses("account-1", user); err != nil {
		t.Fatalf("pull after ttl: %v", err)
	}
	if pullCalls != 2 {
		t.Fatalf("pull calls after ttl = %d, want 2", pullCalls)
	}

	manager.courseService.InvalidateCourseCatalog("account-1")
	if _, err := manager.courseService.PullCourses("account-1", user); err != nil {
		t.Fatalf("pull after invalidate: %v", err)
	}
	if pullCalls != 3 {
		t.Fatalf("pull calls after invalidate = %d, want 3", pullCalls)
	}
}

func TestPullCourseDetailUsesAccountCache(t *testing.T) {
	manager := NewManager(nil, nil)
	now := time.Date(2026, 6, 21, 10, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	manager.courseService.ConfigureCache(5*time.Minute, 5*time.Minute, false, manager.now)

	detailCalls := 0
	manager.CourseDetailer = func(user config.User, classID string) (*CourseDetail, error) {
		detailCalls++
		return &CourseDetail{
			Course: aggregation.Course{Key: classID, CourseName: "课程 A"},
		}, nil
	}

	user := config.User{Account: "18800000000", Password: "secret"}
	first, err := manager.courseService.PullCourseDetailContext(context.Background(), "account-1", user, "class-1")
	if err != nil {
		t.Fatalf("first detail: %v", err)
	}
	first.Course.CourseName = "被改坏"
	first.Works = append(first.Works, aggregation.Work{Name: "被改坏"})
	second, err := manager.courseService.PullCourseDetailContext(context.Background(), "account-1", user, "class-1")
	if err != nil {
		t.Fatalf("second detail: %v", err)
	}
	if detailCalls != 1 {
		t.Fatalf("detail calls = %d, want 1", detailCalls)
	}
	if second.Course.CourseName != "课程 A" {
		t.Fatalf("cached detail course name = %q, want 课程 A", second.Course.CourseName)
	}
	if len(second.Works) != 0 {
		t.Fatalf("cached detail works length = %d, want 0", len(second.Works))
	}

	now = now.Add(5*time.Minute + time.Second)
	if _, err := manager.courseService.PullCourseDetailContext(context.Background(), "account-1", user, "class-1"); err != nil {
		t.Fatalf("detail after ttl: %v", err)
	}
	if detailCalls != 2 {
		t.Fatalf("detail calls after ttl = %d, want 2", detailCalls)
	}

	manager.courseService.InvalidateCourseCatalog("account-1")
	if _, err := manager.courseService.PullCourseDetailContext(context.Background(), "account-1", user, "class-1"); err != nil {
		t.Fatalf("detail after invalidate: %v", err)
	}
	if detailCalls != 3 {
		t.Fatalf("detail calls after invalidate = %d, want 3", detailCalls)
	}
}

func TestProgressHubCanClearCurrentChapter(t *testing.T) {
	hub := NewProgressHub(nil)
	hub.Start("task-id")
	hub.Update("task-id", activity.ProgressUpdate{CurrentChapter: "1 第一章"})
	hub.Update("task-id", activity.ProgressUpdate{CurrentKind: "考试", ClearChapter: true})

	got := hub.Get("task-id", model.TaskStatusRunning)
	if got.CurrentChapter != "" {
		t.Fatalf("CurrentChapter = %q, want empty", got.CurrentChapter)
	}
	if got.CurrentKind != "考试" {
		t.Fatalf("CurrentKind = %q, want 考试", got.CurrentKind)
	}
}

func TestProgressHubAggregatesConcurrentCourseCounts(t *testing.T) {
	hub := NewProgressHub(nil)
	hub.Start("task-id")
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, update := range []activity.ProgressUpdate{
		{CourseKey: "course-a", TotalUnits: 4, CompletedUnits: 3},
		{CourseKey: "course-b", TotalUnits: 6, CompletedUnits: 2, FailedUnits: 1},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			hub.Update("task-id", update)
		}()
	}
	close(start)
	wg.Wait()

	got := hub.Get("task-id", model.TaskStatusRunning)
	if got.TotalUnits != 10 || got.CompletedUnits != 5 || got.FailedUnits != 1 {
		t.Fatalf("aggregated progress = %+v, want total=10 completed=5 failed=1", got)
	}

	hub.Update("task-id", activity.ProgressUpdate{CourseKey: "course-a", TotalUnits: 4, CompletedUnits: 4})
	got = hub.Get("task-id", model.TaskStatusRunning)
	if got.TotalUnits != 10 || got.CompletedUnits != 6 || got.FailedUnits != 1 {
		t.Fatalf("updated progress = %+v, want total=10 completed=6 failed=1", got)
	}
}
