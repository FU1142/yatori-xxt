package task

import (
	"encoding/json"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"
)

func (m *Manager) runScheduledTask(taskID string, handle *TaskHandle) {
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		delete(m.handles, taskID)
		m.mu.Unlock()
	}()
	if handle.ctx.Err() != nil {
		m.finishCanceledTask(taskID)
		return
	}
	var row model.TaskPO
	if err := m.db.First(&row, "id = ?", taskID).Error; err != nil {
		m.finish(taskID, model.TaskStatusFailed, err.Error())
		return
	}
	m.progress.Reload(taskID, row.Status)
	checkpoints := map[string]activity.UnitExecutionCheckpoint{}
	if row.UnitCheckpointJSON != "" {
		if err := json.Unmarshal([]byte(row.UnitCheckpointJSON), &checkpoints); err != nil {
			m.finish(taskID, model.TaskStatusFailed, "任务答题检查点损坏，已停止启动以避免重复提交")
			return
		}
	}
	m.runTask(handle.ctx, row, handle.user, checkpoints)
	if handle.ctx.Err() != nil || m.shouldPreserveRunning() {
		m.finishCanceledTask(taskID)
	}
}
