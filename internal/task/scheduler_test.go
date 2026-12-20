package task

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"gorm.io/gorm"
)

type fixedTaskActivity struct {
	result activity.RunSummary
}

func (a fixedTaskActivity) Login() error                            { return nil }
func (a fixedTaskActivity) Run(context.Context) activity.RunSummary { return a.result }

func newDailyLimitTaskManager(t *testing.T, status string, autoResume bool) (*Manager, *gorm.DB, string) {
	t.Helper()
	db := newManagerTestDB(t)
	if err := db.AutoMigrate(&model.AccountPO{}); err != nil {
		t.Fatal(err)
	}
	account := model.AccountPO{ID: "account-1", AccountType: "XUEXITONG", Account: "18800000000", CoursesCustomJSON: "{}"}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(config.User{
		AccountType:   "XUEXITONG",
		Account:       "18800000000",
		TaskKind:      config.TaskKindTaskPoints,
		CoursesCustom: config.CoursesCustom{IncludeCourses: []string{"class-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := model.TaskPO{
		ID:                 "task-1",
		AccountID:          account.ID,
		Status:             status,
		AutoResume:         autoResume,
		ConfigSnapshotJSON: string(snapshot),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	manager := NewManager(db, NewLogHub(t.TempDir(), 20))
	manager.CoursePuller = func(config.User) ([]aggregation.Course, error) {
		return []aggregation.Course{{Key: "class-1", CourseName: "课程 A"}}, nil
	}
	t.Cleanup(func() { manager.PrepareRestart(2 * time.Second) })
	return manager, db, row.ID
}

func waitForTaskCompletion(t *testing.T, manager *Manager) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		manager.mu.Lock()
		remaining := len(manager.handles)
		manager.mu.Unlock()
		if remaining == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task did not finish in time")
}

func waitForTaskStatus(t *testing.T, db *gorm.DB, taskID string, want string) model.TaskPO {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var row model.TaskPO
		if err := db.First(&row, "id = ?", taskID).Error; err == nil && row.Status == want {
			return row
		}
		time.Sleep(10 * time.Millisecond)
	}
	var row model.TaskPO
	if err := db.First(&row, "id = ?", taskID).Error; err != nil {
		t.Fatalf("load task %s: %v", taskID, err)
	}
	t.Fatalf("task %s status = %q, want %q", taskID, row.Status, want)
	return row
}

func TestStartTaskRunsImmediatelyWithDefaultAndCustomWorkers(t *testing.T) {
	for _, tc := range []struct {
		name        string
		workerCount int
		want        int
	}{
		{"default", 0, config.DefaultWorkerCount},
		{"explicit", 5, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager, db, taskID := newDailyLimitTaskManager(t, model.TaskStatusPending, true)
			if tc.workerCount > 0 {
				var row model.TaskPO
				if err := db.First(&row, "id = ?", taskID).Error; err != nil {
					t.Fatal(err)
				}
				user, err := manager.taskConfig(row)
				if err != nil {
					t.Fatal(err)
				}
				user.WorkerCount = tc.workerCount
				snapshot, _ := json.Marshal(user)
				if err := db.Model(&row).Update("config_snapshot_json", string(snapshot)).Error; err != nil {
					t.Fatal(err)
				}
			}
			gotWorkers := 0
			manager.ActivityFactory = func(_ string, user config.User) Activity {
				gotWorkers = user.EffectiveWorkerCount()
				return fixedTaskActivity{}
			}
			if err := manager.StartTask(taskID, false); err != nil {
				t.Fatalf("StartTask: %v", err)
			}
			waitForTaskStatus(t, db, taskID, model.TaskStatusSuccess)
			if gotWorkers != tc.want {
				t.Fatalf("worker count = %d, want %d", gotWorkers, tc.want)
			}
		})
	}
}
