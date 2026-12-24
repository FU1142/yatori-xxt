package tui

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
)

func testClient(t *testing.T, database string) *client {
	t.Helper()
	db, err := storage.SqliteInit(database)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	s, err := newClient(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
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

func press(m *appModel, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, key := range keys {
		_, cmd = m.Update(keyMsg(key))
	}
	return cmd
}

type sampleCatalog struct {
	invalidated string
}

func (f *sampleCatalog) Invalidate(id string) { f.invalidated = id }
func (f *sampleCatalog) Catalog(context.Context, string) (course.CatalogResult, error) {
	return course.CatalogResult{Courses: []aggregation.Course{
		{Key: "a", CourseName: "高等数学", CourseTeacher: "李老师", IsStart: true, JobCount: 6, JobFinishCount: 3},
		{Key: "b", CourseName: "生物", CourseTeacher: "张老师", IsStart: true},
	}}, nil
}

func (f *sampleCatalog) Detail(_ context.Context, _ string, c aggregation.Course) (*course.Detail, error) {
	return &course.Detail{Course: c, Chapters: aggregation.ChapterList{Knowledge: []aggregation.KnowledgeItem{{ID: 1, Name: "第一章", PointTotal: 3, PointFinished: 1}, {ID: 2, Name: "第二章"}}},
		Works: []aggregation.Work{{Name: "作业一", Status: "待做"}, {Name: "作业二", Status: "已交"}},
		Exams: []aggregation.Exam{{Name: "期中", Status: "待做"}},
	}, nil
}

func sampleModel(t *testing.T) *appModel {
	t.Helper()
	c := testClient(t, filepath.Join(t.TempDir(), "local.db"))
	c.courseService = &sampleCatalog{}
	if err := c.saveAccount(accountpkg.EnsureLearningAccountInput{LoginAccount: "18800000001", PlatformUserID: "42", Name: "张三", SchoolName: "示例大学"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	m := newAppModel(ctx, c)
	t.Cleanup(func() { cancel(); m.workers.Wait() })
	_, cmd := m.Update(m.loadCatalog(false)())
	for _, load := range cmd().(tea.BatchMsg) {
		m.Update(load())
	}
	return m
}

func TestMenuLoginAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local.db")
	var first, second string
	t.Run("login", func(t *testing.T) {
		c := testClient(t, path)
		c.courseService = &sampleCatalog{}
		c.login = func(_ context.Context, s *xxtapi.Session) error {
			if s.Password != "account-password" {
				return xxt.ErrInvalidCredentials
			}
			s.SetCookies([]*http.Cookie{{Name: "UID", Value: "uid-" + s.Name, Path: "/"}})
			return nil
		}
		c.identityFetcher = func(_ context.Context, s *xxtapi.Session) (*xxt.Identity, error) {
			return &xxt.Identity{Phone: s.Name, PlatformUserID: s.GetCookies()[0].Value, DisplayName: "用户" + s.Name, SchoolName: "学校"}, nil
		}
		m := newAppModel(t.Context(), c)
		defer m.workers.Wait()
		defer m.cancelQR()
		if m.modal != modalLogin {
			t.Fatal("missing first login")
		}
		m.Update(tea.KeyMsg{Type: tea.KeyF2})
		if m.loginMode != loginSMS {
			t.Fatal("SMS login unreachable")
		}
		m.Update(tea.KeyMsg{Type: tea.KeyF1})
		for i, phone := range []string{"18800000000", "18800000001"} {
			if i > 0 {
				press(m, "a", "n")
			}
			press(m, phone, "enter", "account-password")
			if strings.Contains(m.View(), "account-password") {
				t.Fatal("password displayed")
			}
			cmd := press(m, "enter")
			_, cmd = m.Update(cmd())
			if cmd == nil || m.modal != modalNone {
				t.Fatalf("login: %s", m.View())
			}
			m.Update(cmd())
			if !strings.Contains(m.View(), "用户"+phone) || !strings.Contains(m.View(), "高等数学") {
				t.Fatal(m.View())
			}
			if i == 0 {
				first = c.settings.ActiveID
			} else {
				second = c.settings.ActiveID
			}
		}
		if first == second || len(m.accounts) != 2 {
			t.Fatal("accounts not distinct")
		}
	})
	t.Run("switch", func(t *testing.T) {
		c := testClient(t, path)
		c.courseService = &sampleCatalog{}
		m := newAppModel(t.Context(), c)
		defer m.workers.Wait()
		if m.modal != modalNone || c.settings.ActiveID != second {
			t.Fatal("last account not restored")
		}
		for _, a := range m.accounts {
			_, cookies, err := accountpkg.NewService(c.db).LoadLearningSession(a.ID)
			if err != nil || len(cookies) != 1 || cookies[0].Value != "uid-"+a.Account {
				t.Fatal("wrong session", err)
			}
		}
		press(m, "a", "up", "enter")
		if c.settings.ActiveID != first {
			t.Fatal("switch not applied")
		}
	})
	c := testClient(t, path)
	c.courseService = &sampleCatalog{}
	m := newAppModel(t.Context(), c)
	defer m.workers.Wait()
	if c.settings.ActiveID != first {
		t.Fatal("switch not saved")
	}
	press(m, "a", "d", "no", "enter")
	if m.modal != modalDeleteAccount {
		t.Fatal("confirmed incorrectly")
	}
	press(m, "esc", "d", "DELETE", "enter")
	if len(m.accounts) != 1 || c.settings.ActiveID != second {
		t.Fatal(m.View())
	}
	var count int64
	if err := c.db.Model(&model.CookiePO{}).Where("account_id = ?", first).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("orphan cookies", err)
	}
	if err := c.deleteAccount(second); err != nil || c.settings.ActiveID != "" {
		t.Fatal("last deletion", err)
	}
}

func TestSettingsUpgradeDefaultsToBuiltin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local.db")
	t.Run("previous schema", func(t *testing.T) {
		c := testClient(t, path)
		if err := c.db.Exec("UPDATE settings SET question_bank_url = 'https://bank.example'").Error; err != nil {
			t.Fatal(err)
		}
		if err := c.db.Exec("ALTER TABLE settings DROP COLUMN answer_mode").Error; err != nil {
			t.Fatal(err)
		}
	})
	s := testClient(t, path).settings
	if s.AnswerMode != config.AnswerBuiltin || s.QuestionBankURL != "https://bank.example" {
		t.Fatal("unexpected migrated settings")
	}
}

func TestSettingsFormSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local.db")
	t.Run("save", func(t *testing.T) {
		c := testClient(t, path)
		m := newAppModel(t.Context(), c)
		m.openSettings()
		m.fields[0].SetValue("0")
		press(m, "enter")
		if m.modal != modalSettings || m.notice == "" || c.settings.WorkerCount != 3 {
			t.Fatal("invalid worker count saved")
		}
		m.fields[0].SetValue("6")
		if view := m.View(); !strings.Contains(view, "题目作答") || !strings.Contains(view, "学习通内置AI") || strings.Contains(view, "AI 地址") || strings.Contains(view, "题库 URL") {
			t.Fatal(view)
		}
		press(m, "down", "left", "down", "http://localhost:8080/bank")
		if view := m.View(); !strings.Contains(view, "题库 URL") || strings.Contains(view, "AI 地址") {
			t.Fatal(view)
		}
		press(m, "enter")
		if c.settings.AnswerMode != config.AnswerBank {
			t.Fatal(m.notice)
		}
		m.openSettings()
		press(m, "down", "left", "down", "https://ai.example/v1", "down", "key-do-not-show", "down", "model", "down", "right")
		if strings.Contains(m.View(), "题库 URL") || strings.Contains(m.View(), "key-do-not-show") || !strings.Contains(m.View(), "Responses") {
			t.Fatal("AI form not masked or wrong protocol")
		}
		press(m, "enter")
		if m.modal != modalNone {
			t.Fatal(m.notice)
		}
	})
	s := testClient(t, path).settings
	if s.AnswerMode != config.AnswerCustom || s.WorkerCount != 6 || s.AIBaseURL != "https://ai.example/v1" || s.AIProtocol != config.Responses || s.AIModel != "model" || s.AIKey != "key-do-not-show" || s.QuestionBankURL != "http://localhost:8080/bank" {
		t.Fatal("missing settings")
	}
}

func TestCourseNavigationAndStaleRequests(t *testing.T) {
	m := sampleModel(t)
	_, hints := m.courseView()
	want := []string{keyHint("↑↓", "移动"), keyHint("←", "模式"), keyHint("Space", "多选"), keyHint("Enter", "开始"), keyHint("a", "账号"), keyHint("s", "设置"), keyHint("r", "刷新"), keyHint("/", "搜索")}
	if !slices.Equal(hints, want) || strings.Contains(m.View(), "▸") {
		t.Fatal(m.View())
	}
	press(m, "right")
	if m.focus != focusCourses {
		t.Fatal("task_points mode should not focus right panel")
	}
	press(m, "left")
	if m.focus != focusMode {
		t.Fatal("left from courses should focus mode rail")
	}
	press(m, "down", "right", "right", " ", "left")
	if m.focus != focusCourses || len(m.items) != 0 {
		t.Fatal(m.View())
	}
	press(m, "left", "up", "enter")
	if m.focus != focusCourses || m.mode != 0 {
		t.Fatal(m.View())
	}
	old := m.generation
	m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Y: 2})
	if m.focus != focusCourses || m.cursor != 0 {
		t.Fatal("click moved focus")
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if m.cursor != 0 || m.detail == nil {
		t.Fatal(m.View())
	}
	m.Update(keyMsg("down"))
	m.Update(detailMsg{gen: old, data: &course.Detail{Course: m.visible[0]}})
	if m.detail != nil {
		t.Fatal("stale detail displayed")
	}
	press(m, "/", "李", "enter")
	if len(m.visible) != 1 || m.visible[0].Key != "a" {
		t.Fatal("search failed")
	}
	prev := m.generation
	cmd := press(m, "r")
	m.Update(catalogMsg{gen: prev, data: course.CatalogResult{}})
	if !m.loading {
		t.Fatal("stale catalog displayed")
	}
	m.Update(cmd())
	if m.client.courseService.(*sampleCatalog).invalidated != m.client.settings.ActiveID || len(m.visible) != 2 {
		t.Fatal("refresh failed")
	}
}

func TestTargetSelection(t *testing.T) {
	for _, tc := range []struct {
		name         string
		modeSteps    int
		keys         []string
		directSubmit bool
		kind         string
		ids          []string
		chapters     []int
	}{
		{"work_save", 1, nil, false, config.TaskKindWorks, []string{course.WorkID("a", aggregation.Work{Name: "作业一"})}, nil},
		{"work_submit", 1, nil, true, config.TaskKindWorks, []string{course.WorkID("a", aggregation.Work{Name: "作业一"})}, nil},
		{"exam_save", 2, nil, false, config.TaskKindExams, []string{course.ExamID("a", aggregation.Exam{Name: "期中"})}, nil},
		{"exam_submit", 2, nil, true, config.TaskKindExams, []string{course.ExamID("a", aggregation.Exam{Name: "期中"})}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sampleModel(t)
			var got config.Batch
			m.client.run = func(_ context.Context, user config.Batch, _ config.AppConfig, _ func(string), _ func(activity.ProgressUpdate)) activity.RunSummary {
				got = user
				return activity.RunSummary{CompletedCourses: 1}
			}
			press(m, "left")
			for range tc.modeSteps {
				press(m, "down")
			}
			press(m, "right", "right")
			if tc.modeSteps == 1 {
				press(m, "down", "enter")
				if m.modal == modalStart || m.batch != nil {
					t.Fatal("unrunnable item should not start or expand to whole course")
				}
				press(m, "up")
			}
			press(m, tc.keys...)
			press(m, " ", "enter")
			if m.modal != modalStart || m.batch != nil {
				t.Fatal(m.View())
			}
			if !strings.Contains(m.View(), "仅保存答案") || !strings.Contains(m.View(), "直接提交") {
				t.Fatal(m.View())
			}
			if tc.directSubmit {
				press(m, "down")
			}
			cmd := press(m, "enter")
			if cmd == nil {
				t.Fatal(m.View())
			}
			m.Update(cmd())
			wantWorkSubmit, wantExamSubmit := 0, 0
			if tc.directSubmit && tc.kind == config.TaskKindWorks {
				wantWorkSubmit = 1
			}
			if tc.directSubmit && tc.kind == config.TaskKindExams {
				wantExamSubmit = 1
			}
			if got.Target == nil || got.Target.ClassID != "a" || !slices.Equal(got.Target.ItemIDs, tc.ids) || !slices.Equal(got.Target.ChapterIDs, tc.chapters) || got.Kind != tc.kind || got.WorkAutoSubmit != wantWorkSubmit || got.ExamAutoSubmit != wantExamSubmit {
				t.Fatalf("got=%+v target=%+v", got, got.Target)
			}
			if !strings.Contains(m.View(), "已完成") {
				t.Fatal(m.View())
			}
		})
	}
}

func TestModeSwitchingAndIsolation(t *testing.T) {
	m := sampleModel(t)
	press(m, " ")
	if len(m.selected) != 1 || !strings.Contains(m.View(), "[✓]") || !strings.Contains(m.View(), "第一章") {
		t.Fatal(m.View())
	}
	if strings.Contains(m.View(), "作业一") || strings.Contains(m.View(), "期中") {
		t.Fatalf("task_points mode should not show works or exams: %s", m.View())
	}
	press(m, "left", "down", "right")
	if len(m.selected) != 0 {
		t.Fatalf("switching mode should clear course selection: %v", m.selected)
	}
	press(m, " ")
	if len(m.selected) != 0 {
		t.Fatalf("courses should not be checkable in works mode: %v", m.selected)
	}
	press(m, "enter", " ")
	if m.focus != focusDetail || len(m.items) != 1 {
		t.Fatalf("enter on course in works mode should focus works list: focus=%v items=%v", m.focus, m.items)
	}
	view := m.View()
	for _, want := range []string{"[✓]", "作业一", "已选 1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %s: %s", want, view)
		}
	}
	if strings.Contains(view, "期中") || strings.Contains(view, "3/6 50%") {
		t.Fatalf("works mode should not show exams or chapter progress: %s", view)
	}
	press(m, "tab")
	if len(m.items) != 0 {
		t.Fatalf("switching mode should clear selected items: %v", m.items)
	}
	view = m.View()
	if !strings.Contains(view, "期中") || strings.Contains(view, "作业一") {
		t.Fatalf("exams mode should only show exams: %s", view)
	}
	press(m, "tab")
	if m.focus != focusCourses {
		t.Fatal("task_points mode should unfocus right panel")
	}
}

func TestSingleCourseTaskPointsStartsDirectly(t *testing.T) {
	m := sampleModel(t)
	var got config.Batch
	m.client.run = func(_ context.Context, user config.Batch, _ config.AppConfig, _ func(string), _ func(activity.ProgressUpdate)) activity.RunSummary {
		got = user
		return activity.RunSummary{CompletedCourses: 1}
	}
	view := m.View()
	if !strings.Contains(view, "3/6 50%") || strings.Contains(view, "极限") || strings.Contains(view, "讲义") || strings.Contains(view, "第二讲") {
		t.Fatal(view)
	}
	cmd := press(m, "enter")
	if m.modal == modalStart || m.batch == nil || cmd == nil {
		t.Fatalf("single course task_points should start directly without modal: modal=%v batch=%v", m.modal, m.batch)
	}
	m.Update(cmd())
	if got.Kind != config.TaskKindTaskPoints || !slices.Equal(got.Courses, []string{"a"}) || got.Target != nil {
		t.Fatalf("unexpected batch: %+v", got)
	}
}

func TestSingleBatchLiveLogsAndFailures(t *testing.T) {
	m := sampleModel(t)
	release := make(chan struct{})
	m.client.run = func(ctx context.Context, u config.Batch, cfg config.AppConfig, log func(string), progress func(activity.ProgressUpdate)) activity.RunSummary {
		if !slices.Equal(u.Courses, []string{"a", "b"}) || u.Target != nil || cfg.WorkerCount != 3 {
			t.Error("wrong course selection")
		}
		log("实时日志 token=secret-val")
		progress(activity.ProgressUpdate{WorkerID: 1, Message: "进行中", CourseKey: "a", CurrentCourse: "高等数学", CurrentTitle: "第一讲"})
		select {
		case <-ctx.Done():
		case <-release:
		}
		return activity.RunSummary{CompletedCourses: 1, FailedCourses: 1, FailedUnits: 2, Failures: []string{"无法获取讲义", "第一讲失败"}}
	}
	cmd := press(m, " ", "down", " ", "enter", "enter")
	_, cmd = m.Update(cmd())
	_, cmd = m.Update(cmd())
	press(m, "esc", "a", ",", "s", "r", "enter", "tab")
	if m.modal != modalNone || m.batch == nil || m.beginBatch(config.Batch{Courses: []string{"c"}}) != nil {
		t.Fatal("unlocked running batch")
	}
	if !strings.Contains(m.View(), "实时日志") || !strings.Contains(m.View(), "第一讲") || strings.Contains(m.View(), "secret-val") {
		t.Fatal(m.View())
	}
	close(release)
	m.Update(cmd())
	if !strings.Contains(m.View(), "失败明细") || !strings.Contains(m.View(), "无法获取讲义") || !strings.Contains(m.View(), "第一讲失败") {
		t.Fatal(m.View())
	}
	press(m, "enter")
	if m.batch != nil || len(m.selected) > 0 || m.modal != modalNone {
		t.Fatal("did not return to courses")
	}
}

func TestQuitCancelsFullLogChannel(t *testing.T) {
	m := sampleModel(t)
	started := make(chan struct{})
	finished := make(chan struct{})
	m.client.run = func(ctx context.Context, _ config.Batch, _ config.AppConfig, log func(string), _ func(activity.ProgressUpdate)) activity.RunSummary {
		close(started)
		for i := 0; i < 200; i++ {
			log("line")
		}
		<-ctx.Done()
		close(finished)
		return activity.RunSummary{Err: ctx.Err()}
	}
	press(m, "enter", "enter")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("batch not started")
	}
	if _, ok := press(m, "q")().(tea.QuitMsg); !ok {
		t.Fatal("quit ignored")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("batch not canceled")
	}
}

func TestTerminalLayouts(t *testing.T) {
	m := sampleModel(t)
	m.visible[0].CourseTeacher = strings.Repeat("李老师", 9)
	check := func(name string) {
		t.Helper()
		for _, size := range [][2]int{{110, 32}, {80, 24}, {72, 16}, {60, 20}, {34, 12}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			s := m.View()
			if w, h := lipgloss.Width(s), lipgloss.Height(s); w != size[0] || h != size[1] {
				t.Errorf("%s %v => %dx%d", name, size, w, h)
			}

		}
	}
	check("courses")
	press(m, "/", "高")
	check("search")
	press(m, "esc", "s")
	if m.modal != modalSettings {
		t.Fatal(m.View())
	}
	press(m, "down", "left", "down")
	m.fields[bankField].SetValue("http://localhost/" + strings.Repeat("a", 70))
	check("settings")
	press(m, "up", "left")
	check("custom AI settings")
	press(m, "esc", " ", "down", " ", "enter")
	if m.modal != modalStart {
		t.Fatal(m.View())
	}
	check("start_multi_task_points")
	cmd := press(m, "esc", "up")
	m.Update(cmd())
	press(m, "left")
	check("mode_rail")
	press(m, "down", "right", "right", "enter")
	if m.modal != modalStart {
		t.Fatal(m.View())
	}
	check("start_works_submit_choice")
	press(m, "esc", "left", "left", "up", "right", "a")
	check("accounts")
	press(m, "d")
	check("delete")
	press(m, "esc", "n")
	defer m.cancelQR()
	m.loginPasswordIn.SetValue(strings.Repeat("a", 64))
	m.loginError = "登录失败"
	check("login")
	press(m, "esc")
	m.batch = &batchView{kind: "任务点", total: 2, logs: []string{"正在读取章节", strings.Repeat("任务进度", 40)}}
	check("running")
}

func TestCourseAndAssessmentDeadlines(t *testing.T) {
	m := sampleModel(t)
	m.width, m.height = 120, 36
	m.visible[0].EndDate = "2028-09-03 14:52"
	m.detail.Chapters.Knowledge = nil
	m.detail.Works = []aggregation.Work{{Name: "待批阅作业", Status: "待批阅", EndAt: time.Date(2027, 1, 4, 22, 0, 0, 0, time.Local).UnixMilli()}}
	m.detail.Exams = []aggregation.Exam{{Name: "期末考试", Status: "未开始"}}
	m.rows = contentRows(m.detail)
	view := m.detailPanel(80, 32)
	for _, want := range []string{"暂无章节", "截止 2028-09-03 14:52"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	m.mode = 1
	view = m.detailPanel(80, 32)
	if !strings.Contains(view, "待批阅作业") || strings.Contains(view, "2027-01-04") {
		t.Fatal(view)
	}
	if m.rows[0].id != "" {
		t.Fatal("completed work is selectable")
	}
	m.mode = 2
	view = m.detailPanel(80, 32)
	if !strings.Contains(view, "期末考试") || !strings.Contains(view, "截止 未知") {
		t.Fatal(view)
	}
	m.detail.Exams[0].DeadlineFailed = true
	m.rows = contentRows(m.detail)
	if view = m.detailPanel(80, 32); !strings.Contains(view, "截止 获取失败") {
		t.Fatal(view)
	}
	m.mode = 0
	m.detail.Incomplete = true
	m.detail.PartialReasons = []string{"chapters_error"}
	view = m.detailPanel(80, 32)
	if strings.Contains(view, "暂无章节") || !strings.Contains(view, "章节加载失败") {
		t.Fatal(view)
	}
}

func TestMixedAssessmentScrollKeepsDeadlineVisible(t *testing.T) {
	m := sampleModel(t)
	m.width, m.height = 100, 22
	m.detail.Works = nil
	for i := 0; i < 30; i++ {
		m.detail.Works = append(m.detail.Works, aggregation.Work{Name: strings.Repeat("长标题", 20), Status: "未交"})
	}
	m.rows = contentRows(m.detail)
	m.mode = 1
	m.focus = focusDetail
	for i := 0; i < 30; i++ {
		m.row = i
		view := m.detailPanel(60, 18)
		if lipgloss.Width(view) > 60 || lipgloss.Height(view) > 18 || !strings.Contains(view, "截止 未知") {
			t.Fatal(view)
		}
	}
}

func TestPrefetchSharesSelectedDetailAndIgnoresStaleResults(t *testing.T) {
	m := sampleModel(t)
	m.resetCourses()
	courses := []aggregation.Course{}
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		courses = append(courses, aggregation.Course{Key: key, IsStart: true})
	}
	cmd := m.courseMessage(catalogMsg{gen: m.generation, data: course.CatalogResult{Courses: courses}})
	batch := cmd().(tea.BatchMsg)
	if len(batch) != coursePrefetchLimit || len(m.pending) != coursePrefetchLimit {
		t.Fatalf("prefetch batch=%d, pending=%v", len(batch), m.pending)
	}
	m.setMode(1)
	m.cursor = 1
	if m.selectCourse() != nil || m.setMode(2) != nil {
		t.Fatal("selection or mode switch restarted a pending request")
	}
	next := m.courseMessage(batch[1]())
	if m.detail == nil || m.detail.Course.Key != "b" || !m.pending["f"] || next == nil {
		t.Fatalf("detail=%v pending=%v", m.detail, m.pending)
	}
	m.courseMessage(batch[0]())
	if m.detail.Course.Key != "b" || m.courseStats["a"].workTotal != 2 || m.courseStats["a"].examTotal != 1 {
		t.Fatal("out-of-order result changed selection or lost stats")
	}
	ctx := m.prefetchCtx
	m.resetCourses()
	if ctx.Err() != context.Canceled || m.courseMessage(next()) != nil || len(m.courseStats) != 0 {
		t.Fatal("refresh retained stale prefetch")
	}
}

func TestConcurrentCourseLanes(t *testing.T) {
	m := sampleModel(t)
	m.width, m.height = 90, 24
	b := &batchView{kindKey: config.TaskKindTaskPoints, total: 4, progress: map[string]activity.ProgressUpdate{}}
	m.batch = b
	m.Update(logLine("正在读取章节"))
	a := activity.ProgressUpdate{WorkerID: 1, Message: "进行中", CourseKey: "a", CurrentCourse: "数学", CurrentTitle: "第一讲", CompletedUnits: 2, TotalUnits: 5}
	c := activity.ProgressUpdate{WorkerID: 2, Message: "进行中", CourseKey: "b", CurrentCourse: "物理", CurrentTitle: "力学", CompletedUnits: 1, FailedUnits: 1, TotalUnits: 8}
	m.Update(a)
	m.Update(c)
	m.Update(a)
	view := m.View()

	for _, want := range []string{"数学", "第一讲", "4/13+", "物理", "力学", "正在读取章节"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
	for _, unwanted := range []string{"正在处理", "最多同时处理", "排队中"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("unexpected redundant copy %q in:\n%s", unwanted, view)
		}
	}
	if strings.Count(view, "▰") == 0 || strings.Count(view, "▱") == 0 {
		t.Fatal(view)
	}
	a.CourseFinished = true
	m.Update(a)
	m.Update(activity.ProgressUpdate{WorkerID: 1, Message: "进行中", CourseKey: "c", CurrentCourse: "化学"})
	m.Update(activity.ProgressUpdate{WorkerID: 3, Message: "进行中", CourseKey: "d", CurrentCourse: "历史"})
	if b.lanes[0].CourseKey != "c" || b.lanes[1].CourseKey != "b" || b.lanes[2].CourseKey != "d" {
		t.Fatal(b.lanes)
	}
	for _, size := range [][2]int{{34, 12}, {48, 16}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view = m.View()
		if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] || !strings.Contains(view, "正在读取章节") {
			t.Fatal(view)
		}
	}
	m.Update(activity.RunSummary{Err: context.Canceled, CompletedCourses: 1})
	if strings.Count(m.View(), "已取消") != 1 || strings.Contains(m.View(), "进行中") {
		t.Fatal(m.View())
	}
}

func TestSameCourseWorkerLanes(t *testing.T) {
	m := sampleModel(t)
	m.width, m.height = 90, 24
	m.batch = &batchView{kindKey: config.TaskKindTaskPoints, total: 1, progress: map[string]activity.ProgressUpdate{}}
	p := activity.ProgressUpdate{CourseKey: "a", CurrentCourse: "数学", TotalUnits: 10, CompletedUnits: 2, WorkerID: 1, CurrentTitle: "第一讲", Message: "进行中"}
	m.Update(p)
	p.WorkerID, p.CurrentTitle = 2, "第二讲"
	m.Update(p)
	view := m.View()
	for _, want := range []string{"第一讲", "第二讲", "完成 2"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
	p.Message, p.CompletedUnits = "已完成", 3
	m.Update(p)
	view = m.View()
	if !strings.Contains(view, "3/10") || !strings.Contains(view, "第一讲") || strings.Contains(view, "第二讲") {
		t.Fatal(view)
	}
}

func TestBatchWorkerAccounting(t *testing.T) {
	m := sampleModel(t)
	m.width, m.height = 110, 32
	m.client.settings.AppConfig.WorkerCount = 12
	m.batch = &batchView{kindKey: config.TaskKindTaskPoints, total: 1, progress: map[string]activity.ProgressUpdate{}}
	p := activity.ProgressUpdate{CourseKey: "a", CurrentCourse: "数学", TotalUnits: 96, CurrentTitle: "第一讲", Message: "进行中"}
	for id := 1; id <= 12; id++ {
		p.WorkerID = id
		m.Update(p)
	}
	for id := 1; id <= 4; id++ {
		p.WorkerID = id
		p.Message = "已完成"
		p.CompletedUnits++
		m.Update(p)
		p.Message = "进行中"
		m.Update(p)
	}
	view := m.View()
	for _, want := range []string{"线程1 ", "线程12"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
	if !strings.Contains(view, "4/96") || strings.Count(view, "4/96") != 1 || strings.Count(view, "✓1") != 4 || strings.Contains(view, "✓0") {
		t.Fatal(view)
	}
	p.Message = "失败"
	p.FailedUnits++
	m.Update(p)
	p.Message = "进行中"
	m.Update(p)
	m.height = 24
	view = m.View()
	for _, want := range []string{"5/96", "✓1 失败1", "另有 3 个线程"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
}
