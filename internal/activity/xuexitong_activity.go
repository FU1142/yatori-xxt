package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type XXTActivity struct {
	Batch              config.Batch
	Client             *xxt.Client
	Settings           config.AppConfig
	searchQuestionBank questionBankSearch

	logf                func(string)
	progressf           func(ProgressUpdate)
	createWorkerSession func(context.Context, *aggregation.Course) (*workerSession, error)
	pullCourses         func(context.Context) ([]aggregation.Course, error)
	scanCourse          func(context.Context, *workerSession, *aggregation.Course) (scanResult, error)

	courseUserID     string
	workExamSlotOnce sync.Once
	workExamSlot     chan struct{}
}

type workerSession struct {
	remoteSession *xuexitongApi.Session
}

type scanResult struct {
	units    []taskUnit
	failures []string
}

type RunSummary struct {
	CompletedCourses, FailedCourses int
	CompletedUnits, FailedUnits     int
	Failures                        []string
	Err                             error
}

type ProgressUpdate struct {
	CourseKey, CurrentCourse, CurrentChapter, CurrentKind, CurrentTitle, Message string
	TotalUnits, CompletedUnits, FailedUnits                                      int
	CourseFinished                                                               bool
}

type taskMeta struct {
	ItemID         string
	CourseName     string
	KnowledgeLabel string
	KnowledgeName  string
	Kind           string
	Title          string
}

type taskUnitError struct{ error }

func (e *taskUnitError) Unwrap() error { return e.error }

func noCardRefresh(err error) error { return &taskUnitError{err} }

func mayRefreshCard(err error) bool {
	var stop *taskUnitError
	return err != nil && !errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) && !errors.As(err, &stop)
}

type taskUnit struct {
	Meta taskMeta
	Run  func(context.Context, *workerSession) error
}

type taskPrefetch struct {
	Card any
	Enc  string
}

func (activity *XXTActivity) SetLogger(logf func(string)) {
	activity.logf = logf
}

func (activity *XXTActivity) SetProgressReporter(progressf func(ProgressUpdate)) {
	activity.progressf = progressf
}

func (activity *XXTActivity) ensureDefaults() {
	if activity.createWorkerSession == nil {
		activity.createWorkerSession = activity.defaultCreateWorkerSession
	}
	if activity.pullCourses == nil {
		activity.pullCourses = activity.defaultPullCourses
	}
	if activity.scanCourse == nil {
		activity.scanCourse = activity.defaultScanCourse
	}
}

func (activity *XXTActivity) log(message string) {
	if activity.logf != nil {
		activity.logf(message)
	}
}

func (activity *XXTActivity) logCourse(course *aggregation.Course, message string) {
	activity.log(fmt.Sprintf("[%s] %s", course.CourseName, message))
}

func (activity *XXTActivity) reportProgress(update ProgressUpdate) {
	if activity.progressf == nil {
		return
	}
	activity.progressf(update)
}

func (activity *XXTActivity) chapterTestEnabled() bool {
	return activity.Batch.Kind == config.TaskKindTaskPoints
}

func (activity *XXTActivity) courseWorkEnabled() bool {
	return activity.Batch.Kind == config.TaskKindWorks
}

func (activity *XXTActivity) examEnabled() bool {
	return activity.Batch.Kind == config.TaskKindExams
}

func (activity *XXTActivity) taskPrefix(meta taskMeta) string {
	return fmt.Sprintf("[%s][%s %s][%s][%s]",
		meta.CourseName,
		meta.KnowledgeLabel,
		meta.KnowledgeName,
		meta.Kind,
		meta.Title,
	)
}

func (activity *XXTActivity) defaultCreateWorkerSession(ctx context.Context, course *aggregation.Course) (*workerSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if activity.Client == nil || activity.Client.AccountID() != activity.Batch.AccountID {
		return nil, errors.New("学习通账号与运行选择不符")
	}
	remoteSession, err := activity.Client.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	ensureSessionUserID(remoteSession)
	if course != nil {
		courseUserID := activity.courseUserID
		if courseUserID == "" {
			return nil, fmt.Errorf("课程用户 ID 不存在")
		}
		remoteSession.UserID = courseUserID
	}
	return &workerSession{
		remoteSession: remoteSession,
	}, nil
}

func ensureSessionUserID(remoteSession *xuexitongApi.Session) {
	if remoteSession == nil || strings.TrimSpace(remoteSession.UserID) != "" {
		return
	}
	for _, cookie := range remoteSession.GetCookies() {
		if cookie == nil {
			continue
		}
		if cookie.Name == "_uid" || cookie.Name == "UID" {
			remoteSession.UserID = cookie.Value
			return
		}
	}
}

func (activity *XXTActivity) defaultPullCourses(ctx context.Context) ([]aggregation.Course, error) {
	session, err := activity.createWorkerSession(ctx, nil)
	if err != nil {
		return nil, err
	}
	courses, err := course.ListCoursesContext(ctx, session.remoteSession)
	if err != nil {
		return nil, err
	}
	courseUserID := strings.TrimSpace(session.remoteSession.UserID)
	if courseUserID == "" {
		return nil, fmt.Errorf("课程列表缺少用户 ID")
	}
	activity.courseUserID = courseUserID
	return courses, nil
}

func (activity *XXTActivity) acquireWorkExamSlot(ctx context.Context) (func(), error) {
	activity.workExamSlotOnce.Do(func() { activity.workExamSlot = make(chan struct{}, 1) })
	select {
	case activity.workExamSlot <- struct{}{}:
		return func() { <-activity.workExamSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
