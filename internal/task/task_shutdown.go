package task

import (
	"errors"
	"log"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/model"
)

func (m *Manager) StopTask(taskID string) error {
	m.mu.Lock()
	handle, exists := m.handles[taskID]
	defer m.mu.Unlock()
	if !exists {
		return errors.New("任务未运行")
	}
	updates := map[string]any{"status": model.TaskStatusStopping, "manually_stopped": true}
	if err := m.updateTask(taskID, updates); err != nil {
		return err
	}
	m.logs.Append(taskID, "收到停止请求")
	handle.cancel()
	return nil
}

func (m *Manager) RecoverRunningTasks() {
	var tasks []model.TaskPO
	if err := m.db.Where("status IN ?", activeTaskStatuses()).Order("created_at ASC, id ASC").Find(&tasks).Error; err != nil {
		log.Printf("读取恢复任务失败: %v", err)
		return
	}
	for _, task := range tasks {
		if err := m.db.Model(&model.TaskPO{}).Where("id = ?", task.ID).Update("metrics_active_since", nil).Error; err != nil {
			m.logs.Append(task.ID, "恢复任务计时失败: "+err.Error())
			continue
		}
		if task.ManuallyStopped || task.Status == model.TaskStatusStopping {
			m.finish(task.ID, model.TaskStatusStopped, "")
			continue
		}
		if !task.AutoResume {
			m.finish(task.ID, model.TaskStatusStopped, "任务未开启自动恢复，服务重启后已停止")
			continue
		}
		if err := m.StartTask(task.ID, true); err != nil {
			m.logs.Append(task.ID, "恢复失败: "+err.Error())
		}
	}
}

func (m *Manager) PrepareRestart(timeout time.Duration) {
	m.mu.Lock()
	m.preserveRunning = true
	handles := make(map[string]*TaskHandle, len(m.handles))
	for taskID, handle := range m.handles {
		handles[taskID] = handle
	}
	m.mu.Unlock()

	for taskID, handle := range handles {
		m.logs.Append(taskID, "客户端正在退出，任务将在下次启动时继续")
		handle.cancel()
	}

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

func (m *Manager) finishCanceledTask(taskID string) {
	if m.shouldPreserveRunning() {
		return
	}
	m.finish(taskID, model.TaskStatusStopped, "")
}

func (m *Manager) shouldPreserveRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.preserveRunning
}
