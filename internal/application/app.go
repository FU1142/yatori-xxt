package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"gorm.io/gorm"
)

type App struct {
	db       *gorm.DB
	provider *xxt.Provider
	courses  *course.Service
	settings model.SettingPO
}

func New(db *gorm.DB) (*App, error) {
	a := account.NewService(db)
	p := xxt.NewProvider(a)
	app := &App{db: db, provider: p, courses: course.NewService(p)}
	if err := db.First(&app.settings, 1).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		app.settings = model.SettingPO{ID: 1, AppConfig: config.DefaultAppConfig()}
		if err := db.Create(&app.settings).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := app.settings.Validate(); err != nil {
		return nil, fmt.Errorf("本地设置无效: %w", err)
	}
	return app, nil
}

func (a *App) Accounts() ([]model.AccountPO, error) {
	var rows []model.AccountPO
	err := a.db.Where("account_type = ?", account.SupportedPlatform).Order("created_at, id").Find(&rows).Error
	return rows, err
}

func (a *App) Catalog(ctx context.Context, id string) (course.CatalogResult, error) {
	return a.courses.Catalog(ctx, id)
}
func (a *App) Detail(ctx context.Context, id string, c aggregation.Course) (*course.Detail, error) {
	return a.courses.Detail(ctx, id, c)
}
func (a *App) Courses() *course.Service   { return a.courses }
func (a *App) Settings() config.AppConfig { return a.settings.AppConfig }

func (a *App) AddAccount(ctx context.Context, username, password string) (model.AccountPO, error) {
	if username == "" || password == "" {
		return model.AccountPO{}, errors.New("账号和密码不能为空")
	}
	remote := xxt.NewSession(username, password)
	if err := xxt.Login(ctx, remote); err != nil {
		return model.AccountPO{}, err
	}
	identity, err := xxt.FetchIdentityFromCache(ctx, remote)
	if err != nil {
		return model.AccountPO{}, err
	}
	if identity == nil || identity.CanonicalAccount() == "" {
		return model.AccountPO{}, errors.New("学习通账号资料不完整")
	}
	saved := model.AccountPO{}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		var err error
		saved, err = account.NewService(tx).EnsureLearningAccountWithSession(account.EnsureLearningAccountInput{
			LoginAccount: identity.CanonicalAccount(), Password: &password, PlatformUserID: identity.PlatformUserID,
			Name: identity.DisplayName, AvatarURL: identity.AvatarURL, SchoolName: identity.SchoolName, Cookies: remote.GetCookies(),
		})
		if err != nil {
			return err
		}
		return tx.Model(&model.SettingPO{}).Where("id = ?", 1).UpdateColumn("active_id", saved.ID).Error
	})
	if err == nil {
		a.provider.Invalidate(saved.ID)
		a.courses.Invalidate(saved.ID)
	}
	return saved, err
}

func (a *App) DeleteAccount(id string) error {
	if id == "" {
		return errors.New("account_id 不能为空")
	}
	settings := a.settings
	err := a.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Delete(&model.AccountPO{}, "id = ?", id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("账号不存在")
		}
		if settings.ActiveID == id {
			settings.ActiveID = ""
			if err := tx.Model(&model.AccountPO{}).Where("account_type = ?", account.SupportedPlatform).Order("created_at, id").Limit(1).Select("id").Scan(&settings.ActiveID).Error; err != nil {
				return err
			}
			return tx.Save(&settings).Error
		}
		return nil
	})
	if err == nil {
		a.settings = settings
		a.provider.Invalidate(id)
		a.courses.Invalidate(id)
	}
	return err
}

func (a *App) SaveSettings(cfg config.AppConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	a.settings.AppConfig = cfg
	if err := a.db.Save(&a.settings).Error; err != nil {
		return err
	}
	return nil
}

func (a *App) Run(ctx context.Context, batch config.Batch, logLine func(string), progress func(activity.ProgressUpdate)) activity.RunSummary {
	runner := activity.XXTActivity{Batch: batch, Client: a.provider.Client(batch.AccountID), Settings: a.settings.AppConfig}
	runner.SetLogger(logLine)
	runner.SetProgressReporter(progress)
	return runner.Run(ctx)
}
