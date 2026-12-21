package tui

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"github.com/yatori-dev/yatori-xxt/internal/task"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func testClient(t *testing.T, database string) *client {
	t.Helper()
	prevToast := toastDuration
	toastDuration = 0
	t.Cleanup(func() { toastDuration = prevToast })
	db, err := storage.SqliteInit(database)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	s, err := newClient(db, config.AppConfig{
		QuestionBank: config.QuestionBankConfig{Endpoints: []string{"https://bank.example/api/search"}, APIKey: "private-question-key", TimeoutSeconds: 30},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.taskManager.PrepareRestart(0)
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func keyMsg(key string) tea.KeyMsg {
	switch key {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
}

func runCmdSync(m *appModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, sub := range v {
			runCmdSync(m, sub)
		}
	case clearToastMsg, taskTickMsg:
		return
	default:
		_, next := m.Update(msg)
		if next != nil {
			switch msg.(type) {
			case loginSuccessMsg, accountDeletedMsg, taskCreatedMsg, tasksLoadedMsg, taskStoppedMsg:
				runCmdSync(m, next)
			}
		}
	}
}

func pressKey(m *appModel, key string) {
	_, cmd := m.Update(keyMsg(key))
	runCmdSync(m, cmd)
}

func typeString(m *appModel, text string) {
	for _, r := range text {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestMenuLoginAndReopen(t *testing.T) {
	database := filepath.Join(t.TempDir(), "local.db")
	t.Run("login", func(t *testing.T) {
		s := testClient(t, database)
		loginCalls := 0
		s.taskManager.LoginChecker = func(_ context.Context, user config.User) (*xxtapi.Session, error) {
			loginCalls++
			if user.Account != "18800000000" && user.Account != "18800000001" || user.Password != "account-password" {
				return nil, xxt.ErrInvalidCredentials
			}
			session := &xxtapi.Session{}
			session.SetCookies([]*http.Cookie{{Name: "UID", Value: "platform-" + user.Account, Domain: ".chaoxing.com", Path: "/"}})
			return session, nil
		}
		s.identityFetcher = func(_ context.Context, session *xxtapi.Session) (*xxt.Identity, error) {
			uid := session.GetCookies()[0].Value
			phone := strings.TrimPrefix(uid, "platform-")
			return &xxt.Identity{Phone: phone, PlatformUserID: uid, DisplayName: "测试用户" + phone, SchoolName: "测试学校"}, nil
		}

		m := newAppModel(t.Context(), s)
		m.width, m.height = 120, 34
		m.resizeComponents()

		var views strings.Builder
		pressKey(m, "tab")
		views.WriteString(m.View())

		pressKey(m, "4")
		views.WriteString(m.View())

		pressKey(m, "1")
		for idx, acct := range []string{"18800000000", "18800000001"} {
			if idx > 0 {
				pressKey(m, "a")
			}
			typeString(m, acct)
			pressKey(m, "enter")
			typeString(m, "account-password")
			pressKey(m, "enter")
			views.WriteString(m.View())
		}

		output := views.String()
		for _, want := range []string{"请先登录", "题库已配置", "测试用户", "测试学校", "测试用户18800000001"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %s in view:\n%s", want, output)
			}
		}
		for _, secret := range []string{"account-password", "private-question-key", "platform-1"} {
			if strings.Contains(output, secret) {
				t.Fatalf("secret %q leaked in terminal output", secret)
			}
		}
		if loginCalls != 2 {
			t.Fatalf("unexpected remote login calls: %d", loginCalls)
		}
	})

	c := testClient(t, database)
	accounts, err := c.accounts()
	if err != nil || len(accounts) != 2 {
		t.Fatalf("accounts: %d err=%v", len(accounts), err)
	}
	for _, a := range accounts {
		if a.Password != "account-password" || !strings.Contains(a.SessionCookies, "platform-") {
			t.Fatal("unexpected credential storage")
		}
		_, cookies, err := c.accountService.LoadLearningSession(a.ID)
		if err != nil || len(cookies) != 1 || cookies[0].Value != "platform-"+a.Account {
			t.Fatal("wrong session after reopening")
		}
	}

	m := newAppModel(t.Context(), c)
	m.width, m.height = 120, 34
	pressKey(m, "down")
	pressKey(m, "enter")
	if c.activeID != accounts[1].ID {
		t.Fatalf("activeID = %s, want %s", c.activeID, accounts[1].ID)
	}
	if !strings.Contains(m.View(), "测试用户"+accounts[1].Account) {
		t.Fatalf("view missing active user:\n%s", m.View())
	}

	pressKey(m, "d")
	typeString(m, "no")
	pressKey(m, "enter")
	if m.modal != modalDeleteAccount {
		t.Fatal("delete modal closed on invalid confirmation")
	}
	pressKey(m, "esc")

	pressKey(m, "d")
	typeString(m, "DELETE")
	pressKey(m, "enter")
	remaining, err := c.accounts()
	if err != nil || len(remaining) != 1 || remaining[0].ID != accounts[0].ID {
		t.Fatalf("remaining accounts = %+v, err=%v", remaining, err)
	}
}

type testActivity struct {
	started, stopped chan struct{}
	progress         func(activity.ProgressUpdate)
}

func (*testActivity) Login() error { return nil }

func (a *testActivity) SetProgressReporter(f func(activity.ProgressUpdate)) { a.progress = f }

func (a *testActivity) Run(ctx context.Context) activity.RunSummary {
	a.progress(activity.ProgressUpdate{TotalUnits: 2, CompletedUnits: 1, Message: "任务测试中"})
	close(a.started)
	<-ctx.Done()
	close(a.stopped)
	return activity.RunSummary{Err: ctx.Err()}
}

func TestMenuTaskLifecycle(t *testing.T) {
	s := testClient(t, filepath.Join(t.TempDir(), "local.db"))
	password := "local-password"
	account, err := s.accountService.EnsureLearningAccountWithSession(accountpkg.EnsureLearningAccountInput{LoginAccount: "18800000000", Password: &password})
	if err != nil {
		t.Fatal(err)
	}
	s.courseService.SetContextPullers(nil, nil)
	s.courseService.SetWarm(false)
	s.taskManager.SetCurrentTime(func() time.Time { return time.Date(2026, 8, 3, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60)) })
	s.taskManager.CoursePuller = func(config.User) ([]aggregation.Course, error) {
		return []aggregation.Course{{Key: "class-local", CourseName: "本地课程", CourseTeacher: "测试教师", JobFinishCount: 1, JobCount: 2}}, nil
	}
	s.taskManager.CourseDetailer = func(config.User, string) (*course.Detail, error) {
		return &course.Detail{
			Course:     aggregation.Course{Key: "class-local", CourseName: "本地课程"},
			TaskPoints: []course.TaskPoint{{ID: "point-local", Kind: "video", Module: "insertvideo", Title: "第一节视频", IsTaskPoint: true}},
		}, nil
	}

	act := &testActivity{started: make(chan struct{}), stopped: make(chan struct{})}
	s.taskManager.ActivityFactory = func(string, config.User) task.Activity { return act }

	m := newAppModel(t.Context(), s)
	m.width, m.height = 120, 34
	m.resizeComponents()

	pressKey(m, "3")
	if !strings.Contains(m.View(), "暂无任务") {
		t.Fatalf("expected empty tasks state:\n%s", m.View())
	}

	pressKey(m, "2")
	if !strings.Contains(m.View(), "本地课程") {
		t.Fatalf("expected course in list:\n%s", m.View())
	}
	pressKey(m, "enter")
	if !strings.Contains(m.View(), "第一节视频") {
		t.Fatalf("expected course detail modal:\n%s", m.View())
	}
	pressKey(m, "esc")

	pressKey(m, " ")
	pressKey(m, "s")
	pressKey(m, "enter")
	pressKey(m, "n")
	pressKey(m, "enter")
	pressKey(m, "y")

	select {
	case <-act.started:
	case <-time.After(4 * time.Second):
		t.Fatalf("task did not start, view:\n%s", m.View())
	}

	if err := s.deleteAccount(account.ID); err == nil {
		t.Fatal("deleted active account")
	}

	var row model.TaskPO
	if err := s.db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	s.logHub.Append(row.ID, "任务日志\x1b[2J")

	pressKey(m, "3")
	pressKey(m, "r")
	view := m.View()
	if !strings.Contains(view, "1/2") || !strings.Contains(view, "任务日志") || strings.Contains(view, "\x1b[2J") {
		t.Fatalf("unexpected task view:\n%s", view)
	}

	pressKey(m, "x")
	pressKey(m, "y")
	select {
	case <-act.stopped:
	case <-time.After(4 * time.Second):
		t.Fatalf("task did not stop, view:\n%s", m.View())
	}
}

func TestLocalAccountDeletionIsAtomic(t *testing.T) {
	s := testClient(t, filepath.Join(t.TempDir(), "local.db"))
	account, err := s.accountService.EnsureLearningAccountWithSession(accountpkg.EnsureLearningAccountInput{LoginAccount: "18800000000"})
	if err != nil {
		t.Fatal(err)
	}
	rows := []any{
		&model.TaskPO{ID: "completed-task", AccountID: account.ID, Status: model.TaskStatusSuccess, ConfigSnapshotJSON: "{}"},
		&model.TaskPointCompletionPO{TaskID: "completed-task", PointHash: "completed-point"},
	}
	for _, row := range rows {
		if err := s.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.deleteAccount(account.ID); err != nil {
		t.Fatal(err)
	}
	for _, row := range append(rows, &model.AccountPO{}) {
		var count int64
		if err := s.db.Model(row).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%T rows = %d, want 0", row, count)
		}
	}
}

func TestMenuKeyboardAndWheelNavigation(t *testing.T) {
	m := newAppModel(context.Background(), testClient(t, filepath.Join(t.TempDir(), "local.db")))
	for _, mode := range []loginMode{loginPassword, loginSMS} {
		m.prepareLoginInputs(mode)
		m.Update(keyMsg("down"))
		typeString(m, "23")
		m.Update(keyMsg("up"))
		typeString(m, "1")
		fields := m.loginInputs()
		if fields[0].Value() != "1" || fields[1].Value() != "23" {
			t.Fatalf("输入焦点错误: %d", mode)
		}
	}
	m.activeTab = tabSettings
	m.Update(keyMsg("down"))
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if m.settingCursor != settingRowQBAPIKey {
		t.Fatal("设置项移动错误")
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	m.Update(keyMsg("k"))
	m.Update(keyMsg("up"))
	if m.settingCursor != 0 {
		t.Fatal("光标越界")
	}
	m.openAIModal(-1)
	for _, v := range []string{"A", "B", "C", "D"} {
		typeString(m, v)
		m.Update(keyMsg("tab"))
	}
	if m.aiFocus != 0 || m.aiNameIn.Value() != "A" || m.aiBaseURLIn.Value() != "B" || m.aiAPIKeyIn.Value() != "C" || m.aiModelIn.Value() != "D" {
		t.Fatal("AI 输入焦点错误")
	}
}
