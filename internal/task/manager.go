package task

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	"gorm.io/gorm"
)

type TaskHandle struct {
	cancel    context.CancelFunc
	accountID string
	courses   taskCourseSelection
	ctx       context.Context
	user      config.User
}

type Activity interface {
	Login() error
	Run(context.Context) activity.RunSummary
}

type progressReportingActivity interface {
	SetProgressReporter(func(activity.ProgressUpdate))
}

type ActivityFactory func(string, config.User) Activity

type LoginChecker func(context.Context, config.User) (*xuexitongApi.Session, error)

const defaultRemoteCallTimeout = 30 * time.Second

type Manager struct {
	db              *gorm.DB
	logs            *LogHub
	progress        *ProgressHub
	courseService   *course.Service
	mu              sync.Mutex
	metricsMu       sync.Mutex
	checkpointMu    sync.Mutex
	handles         map[string]*TaskHandle
	now             func() time.Time
	preserveRunning bool
	workerPools     *activity.AccountWorkerPools
	wg              sync.WaitGroup
	ActivityFactory ActivityFactory
	CoursePuller    course.CoursePuller
	CourseDetailer  course.DetailPuller
	LoginChecker    LoginChecker
	ConfigProvider  func() config.AppConfig
	Sessions        xxt.Acquirer
}

func NewManager(db *gorm.DB, logs *LogHub, courseServices ...*course.Service) *Manager {
	progress := NewProgressHub(db)
	manager := &Manager{
		db:             db,
		logs:           logs,
		progress:       progress,
		handles:        map[string]*TaskHandle{},
		workerPools:    activity.NewAccountWorkerPools(),
		now:            time.Now,
		CoursePuller:   course.DefaultPullCourses,
		CourseDetailer: course.DefaultPullDetail,
		LoginChecker: func(ctx context.Context, user config.User) (*xuexitongApi.Session, error) {
			session := xxt.NewSession(user.Account, user.Password)
			if err := xxt.Login(ctx, session); err != nil {
				return nil, err
			}
			return session, nil
		},
	}
	manager.ActivityFactory = func(taskID string, user config.User) Activity {
		activityInstance := buildXXTActivity(logs, progress, taskID, user, manager.Sessions)
		activityInstance.AccountWorkers = manager.workerPools
		activityInstance.AIProviders = func() []config.AIProviderConfig {
			return manager.currentConfig().AI.Providers
		}
		activityInstance.QuestionBank = func() config.QuestionBankConfig {
			return manager.currentConfig().QuestionBank
		}
		return activityInstance
	}
	if len(courseServices) > 0 {
		manager.courseService = courseServices[0]
	}
	if manager.courseService == nil {
		manager.courseService = course.NewService(
			func(user config.User) ([]aggregation.Course, error) { return manager.CoursePuller(user) },
			func(user config.User, classID string) (*course.Detail, error) {
				return manager.CourseDetailer(user, classID)
			},
		)
	}
	return manager
}

func (m *Manager) SetSessionProvider(sessions xxt.Acquirer) {
	m.Sessions = sessions
	if sessions == nil {
		return
	}
	m.CoursePuller = func(user config.User) ([]aggregation.Course, error) {
		return course.PullCoursesWithSession(sessions, user)
	}
	m.CourseDetailer = func(user config.User, classID string) (*course.Detail, error) {
		return course.PullDetailWithSession(sessions, user, classID)
	}
}

func (m *Manager) SetCurrentTime(clock func() time.Time) {
	m.now = clock
}

func (m *Manager) Progress() *ProgressHub {
	return m.progress
}

func (m *Manager) ProgressSnapshot(taskID, status string) ProgressView {
	return m.progress.Get(taskID, status)
}

func (m *Manager) ProgressSnapshotWithStored(taskID, status, stored string) ProgressView {
	return m.progress.GetWithStored(taskID, status, stored)
}

func (m *Manager) currentConfig() config.AppConfig {
	if m != nil && m.ConfigProvider != nil {
		return m.ConfigProvider()
	}
	return config.AppConfig{}
}

func (m *Manager) taskConfig(task model.TaskPO) (config.User, error) {
	var user config.User
	if strings.TrimSpace(task.ConfigSnapshotJSON) == "" {
		return user, errors.New("任务配置为空")
	}
	if err := json.Unmarshal([]byte(task.ConfigSnapshotJSON), &user); err != nil {
		return user, err
	}
	return user, nil
}

func (m *Manager) currentTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}
