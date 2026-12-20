package task

import (
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/model"
)

func (m *Manager) saveUnitExecutionCheckpoint(taskID string, checkpoint activity.UnitExecutionCheckpoint) error {
	m.checkpointMu.Lock()
	defer m.checkpointMu.Unlock()
	var task model.TaskPO
	if err := m.db.Select("unit_checkpoint_json").Where("id = ?", taskID).First(&task).Error; err != nil {
		return err
	}
	checkpoints := map[string]activity.UnitExecutionCheckpoint{}
	if task.UnitCheckpointJSON != "" {
		if err := json.Unmarshal([]byte(task.UnitCheckpointJSON), &checkpoints); err != nil {
			return fmt.Errorf("读取答题检查点失败: %w", err)
		}
	}
	checkpoints[checkpoint.UnitID] = checkpoint
	data, err := json.Marshal(checkpoints)
	if err != nil {
		return err
	}
	return m.db.Model(&model.TaskPO{}).Where("id = ?", taskID).Update("unit_checkpoint_json", string(data)).Error
}

func (m *Manager) clearUnitExecutionCheckpoint(taskID, unitID string) error {
	m.checkpointMu.Lock()
	defer m.checkpointMu.Unlock()
	var task model.TaskPO
	if err := m.db.Select("unit_checkpoint_json").Where("id = ?", taskID).First(&task).Error; err != nil {
		return err
	}
	checkpoints := map[string]activity.UnitExecutionCheckpoint{}
	if task.UnitCheckpointJSON == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(task.UnitCheckpointJSON), &checkpoints); err != nil {
		return fmt.Errorf("读取答题检查点失败: %w", err)
	}
	delete(checkpoints, unitID)
	data, err := json.Marshal(checkpoints)
	if err != nil {
		return err
	}
	return m.db.Model(&model.TaskPO{}).Where("id = ?", taskID).Update("unit_checkpoint_json", string(data)).Error
}
