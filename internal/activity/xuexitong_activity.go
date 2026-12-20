package activity

import (
	"context"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"math/rand"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

const (
	xxtBlockedRescanRounds = 2
)

type XXTActivity struct {
	User           config.User
	Sessions       xxt.Acquirer
	Client         *xxt.Client
	AccountWorkers *AccountWorkerPools
	executorMu     sync.Mutex
	executor       *taskExecutor

	AIProviders        func() []config.AIProviderConfig
	QuestionBank       func() config.QuestionBankConfig
	searchQuestionBank questionBankSearch

	logf                func(string)
	errorf              func(string, error)
	questionDiagnosticf func(ChapterQuestionDiagnostic) error
	progressf           func(ProgressUpdate)
	createWorkerSession func(context.Context, *aggregation.Course, int) (*workerSession, error)
	pullCourses         func(context.Context) ([]aggregation.Course, error)
	scanCourse          func(context.Context, *workerSession, *aggregation.Course, map[string]struct{}, []blockedNode) (scanResult, error)
	scanNode            func(context.Context, *workerSession, *aggregation.Course, aggregation.ChapterList, aggregation.ChapterList, []int, int, int, int, map[string]struct{}) ([]taskUnit, bool, map[string]struct{}, error)
	runCourseExams      func(context.Context, *workerSession, *aggregation.Course) error
	runCourseWork       func(context.Context, *workerSession, *aggregation.Course, runProgressState) runProgressState
	runCourseExamUnits  func(context.Context, *workerSession, *aggregation.Course, runProgressState) runProgressState
	defaultCourseWork   bool
	defaultCourseExams  bool
	courseUserMu        sync.RWMutex
	courseUserID        string
	workExamSlotOnce    sync.Once
	workExamSlot        chan struct{}
	checkpointMu        sync.RWMutex
	unitCheckpoints     map[string]UnitExecutionCheckpoint
	recordCheckpoint    func(UnitExecutionCheckpoint) error
	clearCheckpoint     func(string) error
	ResumeUnits         map[string]map[string]UnitResult
	RequiredCourses     []string

	unconfirmedTaskPointWrite atomic.Bool
}

func (activity *XXTActivity) SetUnitCheckpointStore(checkpoints map[string]UnitExecutionCheckpoint, record func(UnitExecutionCheckpoint) error, clear func(string) error) {
	if activity == nil {
		return
	}
	activity.checkpointMu.Lock()
	activity.unitCheckpoints = checkpoints
	activity.recordCheckpoint = record
	activity.clearCheckpoint = clear
	activity.checkpointMu.Unlock()
}

func (activity *XXTActivity) unitCheckpoint(unitID string) (UnitExecutionCheckpoint, bool) {
	activity.checkpointMu.RLock()
	defer activity.checkpointMu.RUnlock()
	checkpoint, ok := activity.unitCheckpoints[unitID]
	return checkpoint, ok
}

func (activity *XXTActivity) saveUnitCheckpoint(checkpoint UnitExecutionCheckpoint) error {
	if checkpoint.UnitID == "" {
		return errors.New("任务单元检查点缺少 ID")
	}
	activity.checkpointMu.RLock()
	record := activity.recordCheckpoint
	activity.checkpointMu.RUnlock()
	if record != nil {
		if err := record(checkpoint); err != nil {
			return err
		}
	}
	activity.checkpointMu.Lock()
	if activity.unitCheckpoints == nil {
		activity.unitCheckpoints = map[string]UnitExecutionCheckpoint{}
	}
	activity.unitCheckpoints[checkpoint.UnitID] = checkpoint
	activity.checkpointMu.Unlock()
	return nil
}

func (activity *XXTActivity) clearUnitCheckpoint(unitID string) error {
	if unitID == "" {
		return nil
	}
	activity.checkpointMu.RLock()
	clear := activity.clearCheckpoint
	activity.checkpointMu.RUnlock()
	if clear != nil {
		if err := clear(unitID); err != nil {
			return err
		}
	}
	activity.checkpointMu.Lock()
	delete(activity.unitCheckpoints, unitID)
	activity.checkpointMu.Unlock()
	return nil
}

func (activity *XXTActivity) externalAIProviders() []question.ResponsesProvider {
	if activity == nil || activity.AIProviders == nil {
		return nil
	}
	configured := activity.AIProviders()
	providers := make([]question.ResponsesProvider, 0, len(configured))
	for _, provider := range configured {
		if !provider.Enabled {
			continue
		}
		providers = append(providers, question.ResponsesProvider{
			Name:           provider.Name,
			BaseURL:        provider.BaseURL,
			APIKey:         provider.APIKey,
			Model:          provider.Model,
			TimeoutSeconds: provider.TimeoutSeconds,
			RetryCount:     provider.EffectiveRetryCount(),
		})
	}
	return providers
}

type workerSession struct {
	name          string
	remoteSession *xuexitongApi.Session
}

type blockedNode struct {
	nodeID            int
	label             string
	name              string
	status            string
	unavailablePoints int
}

type scanResult struct {
	units      []taskUnit
	blocked    []blockedNode
	unresolved map[string]struct{}
	chapters   *aggregation.ChapterList
}

type RunSummary struct {
	FailedTaskPoints     int
	FailedWorks          int
	FailedExams          int
	UnresolvedTaskPoints int
	UnresolvedWorks      int
	UnresolvedExams      int
	CompletedCourses     int
	CompletedUnits       int
	FailedCourses        int
	UnconfirmedCourses   int
	FailedUnits          int
	UnfinishedUnits      int
	DeferredUnits        int
	UnresolvedUnits      int
	Err                  error
}

type ProgressUpdate struct {
	FailedTaskPoints     int
	FailedWorks          int
	FailedExams          int
	UnresolvedTaskPoints int
	UnresolvedWorks      int
	UnresolvedExams      int
	CompletedTaskPoint   string
	UnfinishedTaskPoint  string
	CourseKey            string
	TotalUnits           int
	CompletedUnits       int
	FailedUnits          int
	UnresolvedUnits      int
	UnfinishedUnits      int
	CurrentCourse        string
	CurrentChapter       string
	CurrentKind          string
	CurrentTitle         string
	Message              string
	ClearChapter         bool
	UnitResult           *UnitResult
	CourseFinished       bool
}

type UnitResult struct {
	Key       string `json:"key"`
	ItemID    string `json:"itemId,omitempty"`
	ChapterID int    `json:"chapterId,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Title     string `json:"title,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type taskMeta struct {
	ItemID         string
	CourseKey      string
	CourseName     string
	KnowledgeLabel string
	KnowledgeName  string
	KnowledgeID    int
	Kind           string
	Title          string
}

type UnitExecutionCheckpoint struct {
	UnitID                string `json:"unitId"`
	Kind                  string `json:"kind"`
	Stage                 string `json:"stage"`
	AnswerID              string `json:"answerId,omitempty"`
	QuestionIndex         int    `json:"questionIndex,omitempty"`
	PendingWrite          bool   `json:"pendingWrite"`
	LastConfirmedQuestion int    `json:"lastConfirmedQuestion,omitempty"`
	HasConfirmedQuestion  bool   `json:"hasConfirmedQuestion"`
}

type taskUnitState uint8

const (
	taskUnitCompleted taskUnitState = iota
	taskUnitRetryableFailed
	taskUnitTerminalFailed
	taskUnitUnfinished
	taskUnitDeferred
)

type taskUnitError struct {
	state taskUnitState
	err   error
}

func (err *taskUnitError) Error() string {
	if err == nil || err.err == nil {
		return "任务单元处理失败"
	}
	return err.err.Error()
}

func (err *taskUnitError) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.err
}

func terminalTaskError(err error) error {
	return &taskUnitError{state: taskUnitTerminalFailed, err: err}
}

func unfinishedTaskError(err error) error {
	return &taskUnitError{state: taskUnitUnfinished, err: err}
}

func taskStateForError(err error) taskUnitState {
	if err == nil {
		return taskUnitCompleted
	}
	if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) {
		return taskUnitUnfinished
	}
	var classified *taskUnitError
	if errors.As(err, &classified) {
		return classified.state
	}
	return taskUnitRetryableFailed
}

type taskUnit struct {
	Key          string
	Meta         taskMeta
	DocumentRead bool
	Serial       bool
	Run          func(context.Context, *workerSession) error
}

type taskPrefetch struct {
	Card any
	Enc  string
}

type courseSettingsView struct {
	name         string
	includeExams map[string]struct{}
	excludeExams map[string]struct{}
}

type runProgressState struct {
	total      int
	completed  int
	failed     int
	unresolved int
}

func (activity *XXTActivity) SetLogger(logf func(string)) {
	activity.logf = logf
}

func (activity *XXTActivity) SetErrorLogger(logf func(string, error)) {
	activity.errorf = logf
}

func (activity *XXTActivity) SetChapterQuestionDiagnosticLogger(logf func(ChapterQuestionDiagnostic) error) {
	activity.questionDiagnosticf = logf
}

func (activity *XXTActivity) SetProgressReporter(progressf func(ProgressUpdate)) {
	activity.progressf = progressf
}

func (activity *XXTActivity) ensureDefaults() {
	if activity.logf == nil {
		activity.logf = func(string) {}
	}
	if activity.createWorkerSession == nil {
		activity.createWorkerSession = activity.defaultCreateWorkerSession
	}
	if activity.pullCourses == nil {
		activity.pullCourses = activity.defaultPullCourses
	}
	if activity.scanCourse == nil {
		activity.scanCourse = activity.defaultScanCourse
	}
	if activity.scanNode == nil {
		activity.scanNode = activity.defaultScanNode
	}
	examsDefaulted := activity.runCourseExams == nil
	if activity.runCourseExams == nil {
		activity.runCourseExams = activity.defaultRunCourseExams
	}
	if activity.runCourseWork == nil {
		activity.runCourseWork = activity.defaultRunCourseWork
		activity.defaultCourseWork = true
	}
	if examsDefaulted && activity.runCourseExamUnits == nil {
		activity.runCourseExamUnits = activity.defaultRunCourseExamUnits
		activity.defaultCourseExams = true
	}
}

func (activity *XXTActivity) log(message string) {
	activity.ensureDefaults()
	activity.logf(message)
}

func (activity *XXTActivity) logDiagnostic(message string, errText string) {
	level := "[INFO] "
	if errText != "" {
		level = "[ERROR] "
	}
	activity.log(level + message)
}

func (activity *XXTActivity) logError(prefix string, err error) {
	if activity.errorf != nil {
		activity.errorf(strings.TrimSpace(prefix), err)
		return
	}
	activity.log(strings.TrimSpace(prefix) + ": " + err.Error())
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

func (activity *XXTActivity) coursesCustom() config.CoursesCustom {
	return activity.User.CoursesCustom
}

func (activity *XXTActivity) taskWorkerCount() int {
	return activity.User.EffectiveWorkerCount()
}

func buildStringSet(values []string) map[string]struct{} {
	return course.TextSet(values)
}

func containsNormalized(set map[string]struct{}, value string) bool {
	return course.Contains(set, value)
}

func (activity *XXTActivity) shouldStudyCourse(courseItem *aggregation.Course) bool {
	custom := activity.coursesCustom()
	return course.Allowed(course.Course{Key: courseItem.Key, Name: courseItem.CourseName}, custom.IncludeCourses, custom.ExcludeCourses)
}

func (activity *XXTActivity) taskKind() string {
	return strings.TrimSpace(activity.User.TaskKind)
}

func (activity *XXTActivity) scansTaskPoints() bool {
	return activity.taskKind() == config.TaskKindTaskPoints
}

func (activity *XXTActivity) allowsItem(classID, itemID string) bool {
	if len(activity.User.TaskTargets) == 0 {
		return true
	}
	for _, target := range activity.User.TaskTargets {
		if strings.TrimSpace(target.ClassID) != strings.TrimSpace(classID) {
			continue
		}
		for _, allowedID := range target.ItemIDs {
			if strings.TrimSpace(allowedID) == itemID {
				return true
			}
		}
		return false
	}
	return false
}

func (activity *XXTActivity) chapterTestEnabled() bool {
	return activity.taskKind() == config.TaskKindTaskPoints
}

func (activity *XXTActivity) courseWorkEnabled() bool {
	return activity.taskKind() == config.TaskKindWorks
}

func (activity *XXTActivity) examEnabled() bool {
	return activity.taskKind() == config.TaskKindExams
}

func (activity *XXTActivity) workAutoSubmit() int {
	return activity.coursesCustom().WorkAutoSubmit
}

func (activity *XXTActivity) courseSettings(course *aggregation.Course) courseSettingsView {
	if course == nil {
		return courseSettingsView{}
	}
	for _, item := range activity.coursesCustom().CoursesSettings {
		if item.ClassID != "" && item.ClassID == course.Key {
			return courseSettingsView{
				name:         item.Name,
				includeExams: buildStringSet(item.IncludeExams),
				excludeExams: buildStringSet(item.ExcludeExams),
			}
		}
	}
	return courseSettingsView{}
}

func (settings courseSettingsView) allowsExam(name string) bool {
	if len(settings.includeExams) > 0 && !containsNormalized(settings.includeExams, name) {
		return false
	}
	if containsNormalized(settings.excludeExams, name) {
		return false
	}
	return true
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

func (activity *XXTActivity) defaultCreateWorkerSession(ctx context.Context, course *aggregation.Course, workerIndex int) (*workerSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workerIndex > 0 && !sleepContext(ctx, time.Second) {
		return nil, ctx.Err()
	}
	var remoteSession *xuexitongApi.Session
	var err error
	if activity.Client != nil {
		if activity.Client.AccountID() != strings.TrimSpace(activity.User.AccountID) {
			return nil, fmt.Errorf("学习通 Client 账号不匹配: client=%s user=%s", activity.Client.AccountID(), activity.User.AccountID)
		}
		remoteSession, err = activity.Client.WorkerSession(ctx)
	} else if activity.Sessions != nil && activity.User.AccountID != "" {
		remoteSession, err = xxt.NewClient(activity.Sessions, activity.User.AccountID).Acquire(ctx)
	} else {
		remoteSession = xxt.NewSession(activity.User.Account, activity.User.Password)
		err = xxt.Login(ctx, remoteSession)
	}
	if err != nil {
		return nil, err
	}
	ensureSessionUserID(remoteSession)
	if course != nil {
		courseUserID := activity.courseUserIDValue()
		if courseUserID == "" {
			return nil, fmt.Errorf("课程用户 ID 不存在")
		}
		remoteSession.UserID = courseUserID
	}
	return &workerSession{
		name:          remoteSession.Name,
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
	if activity.AccountWorkers != nil {
		executor := activity.taskExecutor()
		value, err := executor.do(ctx, nil, func(ctx context.Context, worker *workerSession) (any, error) {
			courses, err := course.ListCoursesContext(ctx, worker.remoteSession)
			if err == nil {
				if strings.TrimSpace(worker.remoteSession.UserID) == "" {
					return nil, errors.New("课程列表缺少用户 ID")
				}
				activity.setCourseUserID(worker.remoteSession.UserID)
			}
			return courses, err
		})
		if err != nil {
			return nil, err
		}
		return value.([]aggregation.Course), nil
	}
	session, err := activity.createWorkerSession(ctx, nil, -1)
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
	activity.setCourseUserID(courseUserID)
	return courses, nil
}

func (activity *XXTActivity) setCourseUserID(userID string) {
	activity.courseUserMu.Lock()
	activity.courseUserID = strings.TrimSpace(userID)
	activity.courseUserMu.Unlock()
}

func (activity *XXTActivity) courseUserIDValue() string {
	activity.courseUserMu.RLock()
	defer activity.courseUserMu.RUnlock()
	return activity.courseUserID
}

func (activity *XXTActivity) Login() error {
	return activity.LoginContext(context.Background())
}

func (activity *XXTActivity) LoginContext(ctx context.Context) error {
	activity.ensureDefaults()
	if activity.AccountWorkers != nil {
		executor := activity.taskExecutor()
		_, err := executor.do(ctx, nil, func(context.Context, *workerSession) (any, error) { return nil, nil })
		return err
	}
	_, err := activity.createWorkerSession(ctx, nil, -1)
	return err
}

func (activity *XXTActivity) Run(ctx context.Context) RunSummary {
	activity.ensureDefaults()
	defer activity.Close()
	if err := activity.coursesCustom().ValidateSubmitStrategies(); err != nil {
		return RunSummary{Err: err}
	}

	courseList, err := activity.pullCourses(ctx)
	if err != nil {
		activity.log("拉取课程失败: " + err.Error())
		return RunSummary{Err: err}
	}
	rand.Shuffle(len(courseList), func(i, j int) {
		courseList[i], courseList[j] = courseList[j], courseList[i]
	})

	selected := make([]aggregation.Course, 0, len(courseList))
	for _, course := range courseList {
		if activity.shouldStudyCourse(&course) {
			selected = append(selected, course)
		}
	}
	if len(selected) == 0 {
		activity.log("没有匹配的待学习课程")
		return RunSummary{Err: fmt.Errorf("没有匹配的待学习课程")}
	}

	executor := activity.taskExecutor()

	summary, firstErr := activity.runSelectedCourses(ctx, executor, selected)
	if ctx.Err() != nil {
		summary.Err = ctx.Err()
		return summary
	}
	for _, key := range activity.RequiredCourses {
		found := false
		for _, course := range selected {
			if course.Key == key {
				found = true
				break
			}
		}
		if !found {
			summary.FailedCourses++
			activity.reportProgress(ProgressUpdate{CourseKey: key, CourseFinished: true, TotalUnits: 1, UnresolvedUnits: 1,
				UnitResult: &UnitResult{Key: "course_missing:" + key, Title: "课程", Status: "unresolved", Error: "所选课程未出现在学习通课程列表中，无法确认完成"}})
		}
	}
	if summary.CompletedCourses == 0 && firstErr != nil {
		summary.Err = firstErr
		return summary
	}
	if summary.FailedCourses > 0 || summary.UnconfirmedCourses > 0 || summary.FailedUnits > 0 || summary.UnfinishedUnits > 0 || summary.UnresolvedUnits > 0 {
		activity.log(fmt.Sprintf("待学习课程已处理完毕，课程失败 %d 门，远端状态待确认 %d 门%s", summary.FailedCourses, summary.UnconfirmedCourses, summary.unitIssueMessage()))
		return summary
	}
	activity.log("所有待学习课程学习完毕")
	summary.Err = ctx.Err()
	return summary
}

type courseRunResult struct {
	failedTaskPoints     int
	failedWorks          int
	failedExams          int
	unresolvedTaskPoints int
	unresolvedWorks      int
	unresolvedExams      int
	ok                   bool
	completedUnits       int
	failedUnits          int
	unresolvedUnits      int
	unfinishedUnits      int
	unconfirmedCourses   int
	err                  error
	completed            map[string]struct{}
	failed               map[string]struct{}
	terminalFailed       map[string]struct{}
	unfinished           map[string]int
	deferred             map[string]struct{}
	deferredUnits        int
	failureReasons       map[string]string
}

func (activity *XXTActivity) safeRunCourseWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course) (result courseRunResult) {
	defer func() {
		if r := recover(); r != nil && ctx.Err() == nil {
			err := fmt.Errorf("课程运行异常: %v", r)
			activity.logError(fmt.Sprintf("课程运行异常 course=%+v", course), fmt.Errorf("%v\n%s", r, debug.Stack()))
			activity.logCourse(course, err.Error())
			result = courseRunResult{err: err}
		}
	}()
	result = activity.runCourseWithExecutor(ctx, executor, course)
	if result.err != nil || ctx.Err() != nil {
		result.ok = false
	}
	return result
}

func (activity *XXTActivity) taskExecutor() *taskExecutor {
	activity.executorMu.Lock()
	defer activity.executorMu.Unlock()
	if activity.executor == nil {
		activity.executor = newTaskExecutor(activity, activity.taskWorkerCount())
	}
	return activity.executor
}

func (activity *XXTActivity) Close() {
	activity.executorMu.Lock()
	executor := activity.executor
	activity.executor = nil
	activity.executorMu.Unlock()
	if executor != nil {
		executor.close()
	}
}
