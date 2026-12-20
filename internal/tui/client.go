package tui

import (
	"context"

	"github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/task"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"gorm.io/gorm"
)

const (
	platform = "XUEXITONG"
)

type client struct {
	db              *gorm.DB
	logHub          *task.LogHub
	taskManager     *task.Manager
	activeID        string
	accountService  *account.Service
	sessionProvider *xxt.Provider
	courseService   *course.Service

	configStore     *config.AppConfigStore
	identityFetcher func(context.Context, *xuexitongApi.Session) (*xxt.Identity, error)
}

func newClient(db *gorm.DB, cfg config.AppConfig) (*client, error) {
	configStore := config.NewAppConfigStore(cfg)
	logHub := task.NewLogHub(200)
	accountService := account.NewService(db)
	sessionProvider := xxt.NewProvider(accountService)
	app := &client{
		db:     db,
		logHub: logHub,

		accountService:  accountService,
		sessionProvider: sessionProvider,

		configStore:     configStore,
		identityFetcher: xxt.FetchIdentityFromCache,
	}
	var taskManager *task.Manager
	app.courseService = course.NewService(
		func(user config.User) ([]aggregation.Course, error) { return taskManager.CoursePuller(user) },
		func(user config.User, classID string) (*course.Detail, error) {
			return taskManager.CourseDetailer(user, classID)
		},
	)
	app.courseService.SetContextPullers(
		func(ctx context.Context, user config.User) ([]aggregation.Course, error) {
			return course.PullCoursesWithSessionContext(ctx, sessionProvider, user)
		},
		func(ctx context.Context, user config.User, selected aggregation.Course) (*course.Detail, error) {
			return course.PullDetailForCourseWithSessionContext(ctx, sessionProvider, user, selected)
		},
	)
	app.courseService.SetContextCatalogPuller(func(ctx context.Context, user config.User) (course.CatalogResult, error) {
		return course.ListCoursesResultWithSessionContext(ctx, sessionProvider, user)
	})
	taskManager = task.NewManager(db, logHub, app.courseService)
	app.taskManager = taskManager
	if err := taskManager.BackfillTaskMetadata(); err != nil {
		return nil, err
	}
	app.taskManager.SetSessionProvider(sessionProvider)
	app.taskManager.ConfigProvider = app.configStore.Current
	return app, nil
}

func accountToConfig(account model.AccountPO) config.User {
	return config.User{
		AccountType: account.AccountType,
		Account:     account.Account,
		Password:    account.Password,
		AccountID:   account.ID,
	}
}
