package tui

import (
	"context"

	"errors"
	"fmt"
	"strings"

	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"

	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"gorm.io/gorm"
)

func localRemoteError(err error) error { return errors.New(userFacingRemoteError(err)) }

func (l *client) accounts() ([]model.AccountPO, error) {
	accounts := []model.AccountPO{}
	if err := l.db.Where("account_type = ?", accountpkg.SupportedPlatform).Order("created_at, id").Find(&accounts).Error; err != nil {
		return nil, fmt.Errorf("读取账号失败: %w", err)
	}
	return accounts, nil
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

func (l *client) saveAccount(in accountpkg.EnsureLearningAccountInput) error {
	var saved model.AccountPO
	err := l.db.Transaction(func(tx *gorm.DB) error {
		var err error
		saved, err = accountpkg.NewService(tx).EnsureLearningAccountWithSession(in)
		if err != nil {
			return err
		}
		return tx.Model(&model.SettingPO{}).Where("id = ?", 1).UpdateColumn("active_id", saved.ID).Error
	})
	if err != nil {
		return err
	}
	l.settings.ActiveID = saved.ID
	l.sessionProvider.Invalidate(saved.ID)
	l.courseService.Invalidate(saved.ID)
	return nil
}

func (l *client) deleteAccount(id string) error {
	settings := l.settings
	if err := l.db.Transaction(func(tx *gorm.DB) error {
		r := tx.Delete(&model.AccountPO{}, "id = ?", id)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errors.New("账号不存在")
		}
		if settings.ActiveID == id {
			settings.ActiveID = ""
			if err := tx.Model(&model.AccountPO{}).Order("created_at, id").Limit(1).Select("id").Scan(&settings.ActiveID).Error; err != nil {
				return err
			}
			return tx.Save(&settings).Error
		}
		return nil
	}); err != nil {
		return err
	}
	l.settings = settings
	l.sessionProvider.Invalidate(id)
	l.courseService.Invalidate(id)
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
