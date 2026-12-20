package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"gorm.io/gorm"
)

func (m *Manager) CheckLoginSession(ctx context.Context, user config.User) (*xuexitongApi.Session, error) {
	if m.LoginChecker == nil {
		return nil, errors.New("登录检查器未配置")
	}
	loginCtx, cancel := context.WithTimeout(ctx, defaultRemoteCallTimeout)
	defer cancel()
	session, err := m.LoginChecker(loginCtx, user)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(loginCtx.Err(), context.DeadlineExceeded) {
		return nil, course.ErrRemoteTimeout
	}
	return session, err
}

func (m *Manager) StartTask(taskID string, recovering bool) error {
	m.mu.Lock()
	if _, exists := m.handles[taskID]; exists {
		m.mu.Unlock()
		return errors.New("任务已经在运行")
	}
	m.mu.Unlock()

	var task model.TaskPO
	if err := m.db.Where("id = ?", taskID).First(&task).Error; err != nil {
		return errors.New("任务不存在")
	}
	if !recovering && taskStatusActive(task.Status) {
		return errors.New("任务已经启动")
	}
	unitCheckpoints := map[string]activity.UnitExecutionCheckpoint{}
	if task.UnitCheckpointJSON != "" {
		if err := json.Unmarshal([]byte(task.UnitCheckpointJSON), &unitCheckpoints); err != nil {
			message := "任务答题检查点损坏，已停止启动以避免重复提交"
			m.markFailed(task.ID, message)
			return errors.New(message)
		}
	}
	var account model.AccountPO
	if err := m.db.Where("id = ?", task.AccountID).First(&account).Error; err != nil {
		m.markFailed(task.ID, "账号不存在，无法启动任务")
		return errors.New("账号不存在，无法启动任务")
	}
	userConfig, err := m.taskConfig(task)
	if err != nil {
		m.markFailed(task.ID, "任务配置解析失败: "+err.Error())
		return err
	}
	if !isSupportedTaskKind(userConfig.TaskKind) {
		message := "任务类型缺失或无效，旧综合任务不再支持，请重新创建任务"
		m.markFailed(task.ID, message)
		return errors.New(message)
	}
	userConfig.AccountID = task.AccountID
	if userConfig.WorkerCount <= 0 {
		userConfig.WorkerCount = m.currentConfig().Task.EffectiveWorkerCount()
	}
	SetTaskMetadata(&task, userConfig)
	if err := m.db.Model(&model.TaskPO{}).Where("id = ?", task.ID).UpdateColumns(map[string]any{
		"task_kind":               task.TaskKind,
		"course_names_json":       task.CourseNamesJSON,
		"course_identifiers_json": task.CourseIdentifiersJSON,
	}).Error; err != nil {
		return err
	}
	if err := userConfig.CoursesCustom.ValidateSubmitStrategies(); err != nil {
		m.markFailed(task.ID, "任务配置无效: "+err.Error())
		return err
	}
	var courses taskCourseSelection
	var catalog []aggregation.Course
	if task.TargetsPendingValidation {
		catalog = m.courseService.CachedCatalog(task.AccountID)
		if len(userConfig.TaskTargets) == 0 {
			if len(catalog) > 0 {
				courses = selectTaskCourses(catalog, userConfig.CoursesCustom)
			} else {
				courses = fallbackTaskCourseSelection(userConfig)
			}
		} else {
			courses, catalog = taskTargetCourseSelection(catalog, userConfig.TaskTargets)
		}
	} else {
		courses, catalog, err = m.resolveTaskCourseSelectionWithAccount(task.AccountID, userConfig)
		if err != nil {
			if !recovering {
				return fmt.Errorf("拉取课程失败: %w", err)
			}
			courses = fallbackTaskCourseSelection(userConfig)
			m.logs.Append(task.ID, "恢复任务时暂未拉到课程，保留任务并在启动后重新扫描")
		}
	}
	if !recovering {
		if taskID, courseName, ok, err := m.databaseCourseConflict(task.AccountID, task.ID, catalog, courses); err != nil {
			return err
		} else if ok {
			message := fmt.Sprintf("课程正在处理中，不能重复启动: %s，任务: %s", courseName, taskID)
			return errors.New(message)
		}
	}

	runCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	if _, exists := m.handles[taskID]; exists {
		m.mu.Unlock()
		cancel()
		return errors.New("任务已经在运行")
	}
	if taskID, courseName, ok := m.courseConflictLocked(task.AccountID, task.ID, courses); ok {
		m.mu.Unlock()
		cancel()
		message := fmt.Sprintf("课程正在处理中，不能重复启动: %s，任务: %s", courseName, taskID)
		if recovering {
			m.markFailed(task.ID, message)
		}
		return errors.New(message)
	}
	now := m.currentTime()
	updates := map[string]any{"status": model.TaskStatusRunning, "stopped_at": nil, "error_message": ""}
	if task.StartedAt == nil {
		updates["started_at"] = &now
	}
	if !recovering {
		updates["manually_stopped"] = false
	}
	if err := m.updateTask(taskID, updates); err != nil {
		m.mu.Unlock()
		cancel()
		return err
	}
	handle := &TaskHandle{cancel: cancel, ctx: runCtx, accountID: task.AccountID, courses: courses, user: userConfig}
	m.handles[taskID] = handle
	if recovering {
		m.progress.Restore(taskID, task.Status)
	} else {
		m.progress.Start(taskID)
	}
	m.progress.ExpectCourses(taskID, courses.keys, courses.names)
	m.progress.Update(taskID, activity.ProgressUpdate{Message: fmt.Sprintf("开始执行（%d workers 并发）", userConfig.EffectiveWorkerCount())})
	m.wg.Add(1)
	go m.runScheduledTask(taskID, handle)
	m.mu.Unlock()
	return nil
}

func (m *Manager) updateTask(taskID string, updates map[string]any) error {
	m.metricsMu.Lock()
	defer m.metricsMu.Unlock()
	requestedStatus, _ := updates["status"].(string)
	err := m.db.Transaction(func(tx *gorm.DB) error {
		task, err := readMetricTaskForUpdate(tx, taskID)
		if err != nil {
			return err
		}
		if requestedStatus == model.TaskStatusStopping && !taskStatusActive(task.Status) {
			return errors.New("任务已结束")
		}
		if task.ManuallyStopped && (requestedStatus == model.TaskStatusSuccess || requestedStatus == model.TaskStatusFailed || requestedStatus == model.TaskStatusStopped) {
			requestedStatus = model.TaskStatusStopped
			updates["status"] = requestedStatus
			updates["error_message"] = ""
		}
		if status, ok := updates["status"].(string); ok {
			for key, value := range metricClockUpdates(task, status, m.currentTime()) {
				updates[key] = value
			}
		}
		if err := tx.Model(&model.TaskPO{}).Where("id = ?", taskID).Updates(updates).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("保存任务状态失败: %w", err)
	}
	return nil
}

func (m *Manager) runTask(ctx context.Context, row model.TaskPO, userConfig config.User, unitCheckpoints map[string]activity.UnitExecutionCheckpoint) {
	taskID := row.ID
	checkpointDone := make(chan struct{})
	checkpointStopped := make(chan struct{})
	go func() {
		defer close(checkpointStopped)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-checkpointDone:
				return
			case <-ticker.C:
				if err := m.checkpointMetrics(taskID, false); err != nil {
					if m.logs != nil {
						m.logs.Append(taskID, "任务运行时长保存失败: "+err.Error())
					}
				}
			}
		}
	}()
	defer func() {
		close(checkpointDone)
		<-checkpointStopped
		if r := recover(); r != nil {
			stack := debug.Stack()
			log.Printf("任务异常 task=%s panic=%v stack=%s", taskID, r, stack)
			if m.logs != nil {
				m.logs.AppendError(taskID, "任务异常", fmt.Errorf("%v\n%s", r, stack))
			}
			m.finish(taskID, model.TaskStatusFailed, fmt.Sprintf("任务异常: %v", r))
		}
		if err := m.checkpointMetrics(taskID, true); err != nil {
			if m.logs != nil {
				m.logs.Append(taskID, "任务运行时长保存失败: "+err.Error())
			}
		}
	}()

	sessions := m.Sessions
	for {
		if ctx.Err() != nil {
			return
		}
		act := m.ActivityFactory(taskID, userConfig)
		if closer, ok := act.(interface{ Close() }); ok {
			defer closer.Close()
		}
		if checkpointed, ok := act.(*activity.XXTActivity); ok {
			checkpointed.ResumeUnits = map[string]map[string]activity.UnitResult{}
			for courseKey, progress := range m.progress.GetCourseUnitsMap(taskID) {
				checkpointed.RequiredCourses = append(checkpointed.RequiredCourses, courseKey)
				checkpointed.ResumeUnits[courseKey] = progress.UnitResults
			}
			checkpointed.SetUnitCheckpointStore(unitCheckpoints,
				func(checkpoint activity.UnitExecutionCheckpoint) error {
					return m.saveUnitExecutionCheckpoint(taskID, checkpoint)
				},
				func(unitID string) error {
					return m.clearUnitExecutionCheckpoint(taskID, unitID)
				},
			)
		}
		m.reportActivityProgress(act, taskID)
		var loginErr error
		if contextual, ok := act.(interface{ LoginContext(context.Context) error }); ok {
			loginErr = contextual.LoginContext(ctx)
		} else {
			loginErr = act.Login()
		}
		if err := loginErr; err != nil {
			if ctx.Err() != nil {
				return
			}
			m.finish(taskID, model.TaskStatusFailed, err.Error())
			return
		}
		m.logs.Append(taskID, "账号登录成功")
		if ctx.Err() != nil {
			return
		}
		if row.TargetsPendingValidation {
			if err := course.ValidateTaskTargetsWithSession(ctx, sessions, userConfig); err != nil {
				if ctx.Err() != nil {
					return
				}
				m.finish(taskID, model.TaskStatusFailed, err.Error())
				return
			}
			if err := m.updateTask(taskID, map[string]any{"targets_pending_validation": false}); err != nil {
				m.finish(taskID, model.TaskStatusFailed, "保存任务目标校验状态失败: "+err.Error())
				return
			}
			row.TargetsPendingValidation = false
		}
		result := act.Run(ctx)
		if result.Err != nil {
			if ctx.Err() != nil {
				return
			}
			m.finish(taskID, model.TaskStatusFailed, result.Err.Error())
			return
		}
		if ctx.Err() != nil {
			return
		}
		progress := m.progress.Get(taskID, model.TaskStatusRunning)
		result.FailedUnits = max(result.FailedUnits, progress.FailedUnits)
		result.UnresolvedUnits = max(result.UnresolvedUnits, progress.UnresolvedUnits)
		result.UnfinishedUnits = max(result.UnfinishedUnits, progress.UnfinishedUnits)
		if result.FailedUnits > 0 || result.UnresolvedUnits > 0 || result.UnfinishedUnits > 0 || result.FailedCourses > 0 || result.UnconfirmedCourses > 0 {
			m.finish(taskID, model.TaskStatusFailed, incompleteTaskSummary(result, progress))
			return
		}
		m.finish(taskID, model.TaskStatusSuccess, "")
		return
	}
}
