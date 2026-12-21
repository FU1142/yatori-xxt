package task

import (
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"

	"gorm.io/gorm"
)

func incompleteTaskSummary(result activity.RunSummary, progress ProgressView) string {
	message := fmt.Sprintf("任务未全部完成: 已完成 %d 个，课程失败 %d 门，远端状态待确认 %d 门",
		max(result.CompletedUnits, progress.CompletedUnits), result.FailedCourses, result.UnconfirmedCourses)
	message += formatProgressCounts("失败", max(result.FailedUnits, progress.FailedUnits),
		max(result.FailedTaskPoints, progress.FailedTaskPoints), max(result.FailedWorks, progress.FailedWorks), max(result.FailedExams, progress.FailedExams))
	message += formatProgressCounts("待确认", max(result.UnresolvedUnits, progress.UnresolvedUnits),
		max(result.UnresolvedTaskPoints, progress.UnresolvedTaskPoints), max(result.UnresolvedWorks, progress.UnresolvedWorks), max(result.UnresolvedExams, progress.UnresolvedExams))
	unfinished := max(result.UnfinishedUnits, progress.UnfinishedUnits)
	if unfinished > 0 {
		message += fmt.Sprintf("，学习通未完成章节任务点 %d 个", unfinished)
	}
	if result.DeferredUnits > 0 {
		message += fmt.Sprintf("，未开放或带锁任务点 %d 个", result.DeferredUnits)
	}
	return message
}

func formatProgressCounts(prefix string, total, points, works, exams int) string {
	var message string
	counts := [...]int{points, works, exams, total - points - works - exams}
	for i, label := range [...]string{"章节任务点", "作业", "考试", "任务单元"} {
		if counts[i] > 0 {
			message += fmt.Sprintf("，%s%s %d 个", prefix, label, counts[i])
		}
	}
	return message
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
	} else {
		m.logs.Append(taskID, "任务状态: "+status)
	}
	m.progress.Finish(taskID, status, errMsg)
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
