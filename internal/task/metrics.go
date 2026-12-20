package task

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func readMetricTaskForUpdate(tx *gorm.DB, taskID string) (model.TaskPO, error) {
	var task model.TaskPO
	if err := tx.Model(&model.TaskPO{}).Where("id = ?", taskID).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
		return task, err
	}
	err := tx.Select("id", "status", "manually_stopped", "metrics_recorded", "task_points_enabled", "completed_task_points", "active_milliseconds", "metrics_active_since").Where("id = ?", taskID).First(&task).Error
	return task, err
}

func metricClockUpdates(task model.TaskPO, status string, now time.Time) map[string]any {
	updates := map[string]any{}
	if !task.MetricsRecorded {
		return updates
	}
	if task.MetricsActiveSince != nil {
		updates["active_milliseconds"] = task.ActiveMilliseconds + max(0, now.Sub(*task.MetricsActiveSince).Milliseconds())
	}
	var since *time.Time
	if status == model.TaskStatusRunning || (status == model.TaskStatusStopping && task.MetricsActiveSince != nil) {
		since = &now
	}
	updates["metrics_active_since"] = since
	return updates
}

func (m *Manager) checkpointMetrics(taskID string, pause bool) error {
	m.metricsMu.Lock()
	defer m.metricsMu.Unlock()
	return m.db.Transaction(func(tx *gorm.DB) error {
		task, err := readMetricTaskForUpdate(tx, taskID)
		if err != nil {
			return err
		}
		if !task.MetricsRecorded {
			return nil
		}
		status := task.Status
		if pause {
			status = model.TaskStatusStopped
		}
		updates := metricClockUpdates(task, status, m.currentTime())
		if len(updates) == 0 {
			return nil
		}
		return tx.Model(&model.TaskPO{}).Where("id = ?", taskID).Updates(updates).Error
	})
}

func (m *Manager) recordTaskPoint(taskID string, update activity.ProgressUpdate) {
	point := update.CompletedTaskPoint
	completed := true
	if update.UnfinishedTaskPoint != "" {
		point, completed = update.UnfinishedTaskPoint, false
	}
	if point == "" {
		return
	}
	m.metricsMu.Lock()
	defer m.metricsMu.Unlock()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		task, err := readMetricTaskForUpdate(tx, taskID)
		if err != nil {
			return err
		}
		if !task.MetricsRecorded || !task.TaskPointsEnabled || (task.Status != model.TaskStatusRunning && task.Status != model.TaskStatusStopping) {
			return nil
		}
		courseKey := update.CourseKey
		if courseKey == "" {
			courseKey = taskID
		}
		hash := sha256.Sum256([]byte(courseKey + "\x00" + point))
		event := model.TaskPointCompletionPO{TaskID: taskID, PointHash: hex.EncodeToString(hash[:]), CreatedAt: m.currentTime()}
		var change *gorm.DB
		delta := 1
		if completed {
			change = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event)
		} else {
			change = tx.Where("task_id = ? AND point_hash = ?", event.TaskID, event.PointHash).Delete(&model.TaskPointCompletionPO{})
			delta = -1
		}
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected == 0 {
			return nil
		}
		updates := metricClockUpdates(task, task.Status, m.currentTime())
		updates["completed_task_points"] = gorm.Expr("MAX(0, completed_task_points + ?)", delta)
		return tx.Model(&model.TaskPO{}).Where("id = ?", taskID).Updates(updates).Error
	})
	if err != nil {
		if m.logs != nil {
			m.logs.Append(taskID, "任务点指标保存失败: "+err.Error())
		}
	}
}

func (m *Manager) reportActivityProgress(act Activity, taskID string) {
	if reporter, ok := act.(progressReportingActivity); ok {
		reporter.SetProgressReporter(func(update activity.ProgressUpdate) {
			m.recordTaskPoint(taskID, update)
			m.progress.Update(taskID, update)
		})
	}
}
