package task

import (
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"strings"

	"gorm.io/gorm"
)

func incompleteTaskSummary(result activity.RunSummary, progress ProgressView) string {
	message := fmt.Sprintf("任务未全部完成: 已完成 %d 个，课程失败 %d 门，远端状态待确认 %d 门",
		max(result.CompletedUnits, progress.CompletedUnits), result.FailedCourses, result.UnconfirmedCourses)
	failed := max(result.FailedUnits, progress.FailedUnits)
	failedTaskPoints := max(result.FailedTaskPoints, progress.FailedTaskPoints)
	failedWorks := max(result.FailedWorks, progress.FailedWorks)
	failedExams := max(result.FailedExams, progress.FailedExams)
	message += formatProgressCounts("失败", map[string]int{
		"章节任务点": failedTaskPoints,
		"作业":    failedWorks,
		"考试":    failedExams,
	})
	if unclassified := failed - failedTaskPoints - failedWorks - failedExams; unclassified > 0 {
		message += fmt.Sprintf("，失败任务单元 %d 个", unclassified)
	}
	unresolved := max(result.UnresolvedUnits, progress.UnresolvedUnits)
	unresolvedTaskPoints := max(result.UnresolvedTaskPoints, progress.UnresolvedTaskPoints)
	unresolvedWorks := max(result.UnresolvedWorks, progress.UnresolvedWorks)
	unresolvedExams := max(result.UnresolvedExams, progress.UnresolvedExams)
	message += formatProgressCounts("待确认", map[string]int{
		"章节任务点": unresolvedTaskPoints,
		"作业":    unresolvedWorks,
		"考试":    unresolvedExams,
	})
	if unclassified := unresolved - unresolvedTaskPoints - unresolvedWorks - unresolvedExams; unclassified > 0 {
		message += fmt.Sprintf("，待确认任务单元 %d 个", unclassified)
	}
	unfinished := max(result.UnfinishedUnits, progress.UnfinishedUnits)
	if unfinished > 0 {
		message += fmt.Sprintf("，学习通未完成章节任务点 %d 个", unfinished)
	}
	if result.DeferredUnits > 0 {
		message += fmt.Sprintf("，未开放或带锁任务点 %d 个", result.DeferredUnits)
	}
	return message
}

func formatProgressCounts(prefix string, counts map[string]int) string {
	labels := []string{"章节任务点", "作业", "考试"}
	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		if count := counts[label]; count > 0 {
			parts = append(parts, fmt.Sprintf("%s%s %d 个", prefix, label, count))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "，" + strings.Join(parts, "，")
}

func (m *Manager) finish(taskID, status, errMsg string) error {
	now := m.currentTime()
	updates := map[string]any{
		"status":        status,
		"stopped_at":    &now,
		"error_message": errMsg,
	}
	if err := m.updateTask(taskID, updates); err != nil {
		m.logs.Append(taskID, "任务状态保存失败: "+err.Error())
		return err
	}
	status = updates["status"].(string)
	errMsg = updates["error_message"].(string)
	if errMsg != "" {
		m.logs.Append(taskID, status+": "+errMsg)
		m.progress.Finish(taskID, status, errMsg)
	} else {
		m.logs.Append(taskID, "任务状态: "+status)
		m.progress.Finish(taskID, status, "")
	}
	if status == model.TaskStatusStopped {
		if err := m.deleteStoppedTask(taskID); err != nil {
			m.logs.Append(taskID, "已停止任务记录删除失败: "+err.Error())
			return err
		}
	}
	return nil
}

func (m *Manager) deleteStoppedTask(taskID string) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("task_id = ?", taskID).Delete(&model.TaskPointCompletionPO{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", taskID).Delete(&model.TaskPO{}).Error
	})
}

func (m *Manager) markFailed(taskID, message string) {
	m.finish(taskID, model.TaskStatusFailed, message)
}
