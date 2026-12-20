package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/task"

	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var errActiveTask = errors.New("请先停止账号的所有任务")

func localRemoteError(err error) error { return errors.New(userFacingRemoteError(err)) }

func (l *client) accounts() ([]model.AccountPO, error) {
	accounts := []model.AccountPO{}
	if err := l.db.Where("account_type = ?", platform).Order("created_at, id").Find(&accounts).Error; err != nil {
		return nil, fmt.Errorf("读取账号失败: %w", err)
	}
	return accounts, nil
}

func (l *client) account(id string) (*model.AccountPO, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("账号 ID 不能为空")
	}
	var account model.AccountPO
	err := l.db.Where("id = ? AND account_type = ?", id, platform).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("账号不存在")
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func (l *client) loginProfile(ctx context.Context, cache *xxtapi.Session) (*xxt.Profile, error) {
	if cache == nil {
		return nil, errors.New("学习通未返回登录会话")
	}
	identity, err := l.identityFetcher(ctx, cache)
	if err != nil {
		return nil, localRemoteError(err)
	}
	if identity == nil || identity.CanonicalAccount() == "" {
		return nil, errors.New("学习通账号资料不完整")
	}
	profile := &xxt.Profile{PlatformUserID: identity.PlatformUserID, DisplayName: identity.DisplayName, SchoolName: identity.SchoolName}
	profile.LoginAccount = identity.CanonicalAccount()
	profile.AvatarURL = identity.AvatarURL
	return profile, nil
}

func (l *client) saveAccount(loginAccount string, password *string, profile *xxt.Profile, cache *xxtapi.Session) error {
	account, err := l.accountService.EnsureLearningAccountWithSession(accountpkg.EnsureLearningAccountInput{LoginAccount: loginAccount, Password: password, PlatformUserID: profile.PlatformUserID, Name: profile.DisplayName, AvatarURL: profile.AvatarURL, SchoolName: profile.SchoolName, Cookies: cache.GetCookies()})
	if err != nil {
		return fmt.Errorf("保存账号失败: %w", err)
	}
	l.activeID = account.ID
	l.sessionProvider.Invalidate(account.ID)
	l.courseService.InvalidateCourseCatalog(account.ID)
	return nil
}

func (l *client) deleteAccount(id string) error {
	if _, err := l.account(id); err != nil {
		return err
	}
	if err := l.db.Transaction(func(tx *gorm.DB) error {
		var active int64
		if err := tx.Model(&model.TaskPO{}).Where("account_id = ? AND status IN ?", id, []string{model.TaskStatusPending, model.TaskStatusRunning, model.TaskStatusStopping}).Count(&active).Error; err != nil {
			return fmt.Errorf("读取账号任务失败: %w", err)
		}
		if active > 0 {
			return errActiveTask
		}
		if err := tx.Where("task_id IN (?)", tx.Model(&model.TaskPO{}).Select("id").Where("account_id = ?", id)).Delete(&model.TaskPointCompletionPO{}).Error; err != nil {
			return err
		}
		if err := tx.Where("account_id = ?", id).Delete(&model.TaskPO{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", id).Delete(&model.AccountPO{}).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		if errors.Is(err, errActiveTask) {
			return err
		}
		return fmt.Errorf("删除账号失败: %w", err)
	}
	l.sessionProvider.Invalidate(id)
	l.courseService.InvalidateCourseCatalog(id)
	return nil
}

var (
	errRemoteTimeout = errors.New("学习通响应超时，请稍后重试")
	errRemoteBusy    = errors.New("学习通服务繁忙，请稍后重试")
)

func userFacingRemoteError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errRemoteTimeout) {
		return errRemoteTimeout.Error()
	}
	if errors.Is(err, xxt.ErrRemoteTimeout) {
		return errRemoteTimeout.Error()
	}
	if errors.Is(err, xxt.ErrRemoteBusy) {
		return errRemoteBusy.Error()
	}
	if errors.Is(err, xxt.ErrRiskControl) {
		return xxt.ErrRiskControl.Error()
	}
	if errors.Is(err, xxt.ErrInvalidCredentials) {
		return xxt.ErrInvalidCredentials.Error()
	}
	if isSessionExpired(err) {
		return xxt.ErrSessionExpired.Error()
	}
	text := strings.TrimSpace(err.Error())
	lower := strings.ToLower(text)
	switch {
	case text == "课程不存在":
		return "课程不存在"
	case strings.Contains(text, "账号") && (strings.Contains(text, "密码") || strings.Contains(text, "登录")):
		return "学习通账号或密码错误"
	case strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(text, "超时"):
		return errRemoteTimeout.Error()
	case strings.Contains(lower, "status code: 500") ||
		strings.Contains(lower, "status code: 502") ||
		strings.Contains(lower, "status code: 503") ||
		strings.Contains(lower, "status code: 504") ||
		strings.Contains(text, "繁忙"):
		return errRemoteBusy.Error()
	case strings.Contains(text, "章节为空") ||
		strings.Contains(text, "课程章节数据异常"):
		return "课程数据异常，暂时无法处理"
	default:
		return "学习通请求失败，请稍后重试"
	}
}

func isSessionExpired(err error) bool {
	return err != nil && (errors.Is(err, xxt.ErrSessionExpired) || strings.Contains(err.Error(), xxt.ErrSessionExpired.Error()))
}

func userFacingTaskStartError(err error) string {
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(err.Error())
	switch {
	case strings.Contains(text, "课程正在处理中"),
		strings.Contains(text, "任务已经"),
		strings.Contains(text, "任务不存在"),
		strings.Contains(text, "账号不存在"),
		strings.Contains(text, "任务配置解析失败"):
		return text
	case strings.HasPrefix(text, "拉取课程失败:"):
		return userFacingRemoteError(errors.New(strings.TrimSpace(strings.TrimPrefix(text, "拉取课程失败:"))))
	default:
		return userFacingRemoteError(err)
	}
}

func (l *client) createTask(account model.AccountPO, classIDs []string, kind string, workerCount int) error {
	user := accountToConfig(account)
	user.TaskKind = kind
	if workerCount <= 0 {
		workerCount = l.configStore.Current().Task.EffectiveWorkerCount()
	}
	user.WorkerCount = workerCount
	user.CoursesCustom.IncludeCourses = classIDs
	snapshot, err := json.Marshal(user)
	if err != nil {
		return fmt.Errorf("保存任务配置失败: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("生成任务 ID 失败: %w", err)
	}
	row := model.TaskPO{ID: id.String(), AccountID: account.ID, Status: model.TaskStatusPending, AutoResume: true, ConfigSnapshotJSON: string(snapshot), MetricsRecorded: true, TaskPointsEnabled: kind == config.TaskKindTaskPoints}
	task.SetTaskMetadata(&row, user)
	if err := l.db.Create(&row).Error; err != nil {
		return fmt.Errorf("保存任务失败: %w", err)
	}
	if err := l.taskManager.StartTask(row.ID, false); err != nil {
		if cleanupErr := l.db.Where("id = ? AND status = ?", row.ID, model.TaskStatusPending).Delete(&model.TaskPO{}).Error; cleanupErr != nil {
			return fmt.Errorf("任务启动失败，清理任务失败: %w", errors.Join(err, cleanupErr))
		}
		return errors.New(userFacingTaskStartError(err))
	}
	return nil
}

func (l *client) taskLogs(id string) ([]string, error) {
	if filepath.Base(id) != id || strings.ContainsAny(id, `/\\`) {
		return nil, errors.New("任务 ID 无效")
	}
	file, err := os.Open(filepath.Join(l.configStore.Current().Log.TaskDir, id+".log"))
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取任务日志失败: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("读取任务日志失败: %w", err)
	}
	const maxBytes int64 = 256 * 1024
	offset := max(int64(0), info.Size()-maxBytes)
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("读取任务日志失败: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes))
	if err != nil {
		return nil, fmt.Errorf("读取任务日志失败: %w", err)
	}
	if offset > 0 {
		if index := bytes.IndexByte(data, '\n'); index >= 0 {
			data = data[index+1:]
		} else {
			data = nil
		}
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(data) == 0 {
		lines = []string{}
	}
	if len(lines) > 200 {
		lines = lines[len(lines)-200:]
	}
	return lines, nil
}
