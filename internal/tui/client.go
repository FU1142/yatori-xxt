package tui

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

	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"gorm.io/gorm"
)

type courseSource interface {
	Catalog(context.Context, string) (course.CatalogResult, error)
	Detail(context.Context, string, aggregation.Course) (*course.Detail, error)
	Invalidate(string)
}

type client struct {
	db       *gorm.DB
	settings model.SettingPO

	sessionProvider *xxt.Provider
	courseService   courseSource
	identityFetcher func(context.Context, *xuexitongApi.Session) (*xxt.Identity, error)
	login           func(context.Context, *xuexitongApi.Session) error
	run             func(context.Context, config.Batch, config.AppConfig, func(string), func(activity.ProgressUpdate)) activity.RunSummary
}

func newClient(db *gorm.DB) (*client, error) {
	accounts := account.NewService(db)
	sessions := xxt.NewProvider(accounts)
	c := &client{db: db, sessionProvider: sessions, courseService: course.NewService(sessions), identityFetcher: xxt.FetchIdentityFromCache, login: xxt.Login}
	c.run = c.execute
	if err := db.First(&c.settings, 1).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		c.settings = model.SettingPO{ID: 1, AppConfig: config.DefaultAppConfig()}
		if err := db.Create(&c.settings).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := c.settings.Validate(); err != nil {
		return nil, fmt.Errorf("本地设置无效: %w", err)
	}
	return c, nil
}

func (c *client) saveSettings(settings model.SettingPO) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	if err := c.db.Save(&settings).Error; err != nil {
		return err
	}
	c.settings = settings
	return nil
}

func (c *client) execute(ctx context.Context, user config.Batch, settings config.AppConfig, logLine func(string), progress func(activity.ProgressUpdate)) activity.RunSummary {
	act := activity.XXTActivity{Batch: user, Client: c.sessionProvider.Client(user.AccountID), Settings: settings}
	act.SetLogger(logLine)

	act.SetProgressReporter(progress)
	return act.Run(ctx)
}
