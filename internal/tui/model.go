package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"golang.org/x/term"
)

var (
	phonePattern = regexp.MustCompile("^1[3-9][0-9]{9}$")
	codePattern  = regexp.MustCompile("^[0-9]{4,8}$")

	kinds = []string{
		config.TaskKindTaskPoints,
		config.TaskKindWorks,
		config.TaskKindExams,
	}
	labels = map[string]string{
		"task_points": "任务点",
		"works":       "作业",
		"exams":       "考试",
		"pending":     "待启动",
		"running":     "运行中",
		"stopping":    "停止中",
		"stopped":     "已停止",
		"failed":      "失败",
		"success":     "已完成",
	}
)

type tabID int

const (
	tabAccounts tabID = iota
	tabCourses
	tabTasks
	tabSettings
)

var tabNames = []struct {
	id    tabID
	label string
}{
	{tabAccounts, "账号"},
	{tabCourses, "课程"},
	{tabTasks, "任务"},
	{tabSettings, "设置"},
}

type modalKind int

const (
	modalNone modalKind = iota
	modalLogin
	modalDeleteAccount
	modalCourseDetail
	modalStartTask
	modalStopTask
	modalEditSetting
	modalEditAI
)

type toastKind int

const (
	toastInfo toastKind = iota
	toastSuccess
	toastError
)

type toastState struct {
	kind toastKind
	text string
	id   int
}

type loginMode int

const (
	loginPassword loginMode = iota
	loginSMS
)

type (
	accountsLoadedMsg struct {
		accounts []model.AccountPO
		err      error
	}
	loginSuccessMsg struct {
		name string
	}
	loginErrMsg struct {
		err error
	}
	qrStartedMsg struct {
		session *xxt.QRLogin
		ascii   string
		gen     int
		err     error
	}
	qrPollMsg struct {
		gen    int
		status string
		err    error
	}
	smsSentMsg struct {
		session *xxt.SMSLogin
		phone   string
		err     error
	}
	accountDeletedMsg struct {
		err error
	}
	coursesLoadedMsg struct {
		accountID  string
		courses    []aggregation.Course
		processing map[string]string
		err        error
	}
	courseDetailLoadedMsg struct {
		courseID string
		detail   *course.Detail
		err      error
	}
	taskCreatedMsg struct {
		title string
		kind  string
		err   error
	}
	tasksLoadedMsg struct {
		page    int
		rows    []model.TaskPO
		hasMore bool
		err     error
	}
	taskLogsLoadedMsg struct {
		taskID string
		lines  []string
		err    error
	}
	taskStoppedMsg struct {
		err error
	}
	taskTickMsg   struct{}
	clearToastMsg struct {
		id int
	}
)

type appModel struct {
	client *client
	ctx    context.Context

	width  int
	height int

	activeTab tabID
	modal     modalKind
	toast     toastState
	toastSeq  int

	spinner spinner.Model

	accounts       []model.AccountPO
	accountCursor  int
	accountsLoaded bool

	loginMode       loginMode
	loginAccountIn  textinput.Model
	loginPasswordIn textinput.Model
	loginPhoneIn    textinput.Model
	loginSMSCodeIn  textinput.Model
	loginFocus      int
	loginBusy       bool
	loginStatusText string
	loginError      string
	smsSession      *xxt.SMSLogin
	smsSentPhone    string
	qrSession       *xxt.QRLogin
	qrASCII         string
	qrStatus        string
	qrError         string
	qrLoading       bool
	qrGen           int
	qrCancel        context.CancelFunc

	deleteTarget model.AccountPO
	deleteInput  textinput.Model
	deleteBusy   bool
	deleteError  string

	coursesAccountID string
	courses          []aggregation.Course
	coursesProc      map[string]string
	coursesLoading   bool
	coursesLoaded    bool
	coursesErr       string
	courseCursor     int
	courseScroll     int
	courseSelected   map[string]bool
	courseFilterMode bool
	courseFilterIn   textinput.Model

	detailLoading  bool
	detailCourseID string
	detailData     *course.Detail
	detailErr      string
	detailViewport viewport.Model

	startCourseIDs   []string
	startCourseNames []string
	startKindIdx     int
	startWorkerCount int
	startConfirmStep bool
	startConfirmBtn  int
	startBusy        bool
	startErr         string

	tasks        []model.TaskPO
	tasksPage    int
	tasksHasMore bool

	tasksErr        string
	taskCursor      int
	taskFocusLogs   bool
	taskInspectJSON bool
	taskAutoFollow  bool

	taskLogLines []string
	taskLogErr   string
	taskLogView  viewport.Model

	stopTargetID    string
	stopTargetTitle string
	stopConfirmBtn  int
	stopBusy        bool
	stopErr         string

	settingCursor    int
	settingEditField int
	settingEditIn    textinput.Model
	settingEditTitle string
	settingEditHint  string
	settingEditErr   string
	aiNameIn         textinput.Model
	aiBaseURLIn      textinput.Model
	aiAPIKeyIn       textinput.Model
	aiModelIn        textinput.Model
	aiFocus          int
	aiEditIndex      int
	aiEditErr        string
}

func newInput(placeholder string, limit, width int, secret bool) textinput.Model {
	in := textinput.New()
	in.Placeholder, in.CharLimit, in.Width = placeholder, limit, width
	if secret {
		in.EchoMode, in.EchoCharacter = textinput.EchoPassword, '*'
	}
	return in
}

func newAppModel(ctx context.Context, c *client) *appModel {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(colorPrimary)

	m := &appModel{
		client:          c,
		ctx:             ctx,
		width:           110,
		height:          32,
		activeTab:       tabAccounts,
		spinner:         sp,
		loginAccountIn:  newInput("请输入手机号", 256, 38, false),
		loginPasswordIn: newInput("输入登录密码", 1024, 38, true),
		loginPhoneIn:    newInput("请输入手机号", 11, 38, false),
		loginSMSCodeIn:  newInput("请输入验证码", 8, 38, true),
		deleteInput:     newInput("输入 DELETE 确认删除", 16, 32, false),
		courseFilterIn:  newInput("按课程名或教师筛选", 64, 28, false),
		settingEditIn:   newInput("", 512, 44, false),
		aiNameIn:        newInput("例如 OpenAI", 64, 40, false),
		aiBaseURLIn:     newInput("https://api.openai.com/v1", 256, 40, false),
		aiAPIKeyIn:      newInput("sk-...", 256, 40, true),
		aiModelIn:       newInput("例如 gpt-4o-mini", 128, 40, false),
		courseSelected:  make(map[string]bool),
		coursesProc:     make(map[string]string),
		detailViewport:  viewport.New(76, 18),
		taskLogView:     viewport.New(50, 16),
		taskAutoFollow:  true,
	}
	if accounts, err := c.accounts(); err == nil {
		m.syncAccounts(accounts)
		m.accountsLoaded = true
	}
	if len(m.accounts) == 0 {
		m.prepareLoginInputs(loginPassword)
	}
	return m
}

func (m *appModel) isInlineLogin() bool {
	return m.modal == modalNone && m.activeTab == tabAccounts && len(m.accounts) == 0
}

func (m *appModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.spinner.Tick,
		m.tickTasksCmd(),
	}
	if !m.accountsLoaded {
		cmds = append(cmds, m.loadAccountsCmd())
	} else if acc, ok := m.activeAccount(); ok {
		cmds = append(cmds, m.loadTasksCmd(acc.ID, 0))
	} else {
		cmds = append(cmds, textinput.Blink, m.startQRLoginCmd())
	}
	return tea.Batch(cmds...)
}

func (m *appModel) activeAccount() (model.AccountPO, bool) {
	if len(m.accounts) == 0 {
		return model.AccountPO{}, false
	}
	for _, a := range m.accounts {
		if a.ID == m.client.activeID {
			return a, true
		}
	}
	m.client.activeID = m.accounts[0].ID
	return m.accounts[0], true
}

func (m *appModel) syncAccounts(accounts []model.AccountPO) {
	m.accounts = accounts
	if len(accounts) == 0 {
		m.client.activeID = ""
		m.accountCursor = 0
		return
	}
	for i, a := range accounts {
		if a.ID == m.client.activeID {
			if m.accountCursor >= len(accounts) {
				m.accountCursor = i
			}
			m.accountCursor = max(0, m.accountCursor)
			return
		}
	}
	m.client.activeID = accounts[0].ID
	m.accountCursor = 0
}

var toastDuration = 4 * time.Second

func (m *appModel) setToast(kind toastKind, text string) tea.Cmd {
	m.toastSeq++
	id := m.toastSeq
	m.toast = toastState{kind: kind, text: clean(text), id: id}
	if toastDuration <= 0 {
		return nil
	}
	return tea.Tick(toastDuration, func(time.Time) tea.Msg {
		return clearToastMsg{id: id}
	})
}

func (m *appModel) switchTab(tab tabID) tea.Cmd {
	if m.activeTab == tab {
		return nil
	}
	wasInlineLogin := m.isInlineLogin()
	m.activeTab = tab
	m.courseFilterMode = false
	m.courseFilterIn.Blur()
	m.taskFocusLogs = false
	if wasInlineLogin && tab != tabAccounts {
		m.cancelQR()
		m.blurLoginInputs()
	}
	switch tab {
	case tabAccounts:
		if len(m.accounts) == 0 {
			m.prepareLoginInputs(m.loginMode)
			return tea.Batch(textinput.Blink, m.startQRLoginCmd())
		}
		return m.loadAccountsCmd()
	case tabCourses:
		acc, ok := m.activeAccount()
		if !ok {
			return nil
		}
		if !m.coursesLoaded || m.coursesAccountID != acc.ID {
			return m.loadCoursesCmd(acc, false)
		}
		return nil
	case tabTasks:
		acc, ok := m.activeAccount()
		if !ok {
			return nil
		}
		return m.loadTasksCmd(acc.ID, m.tasksPage)
	case tabSettings:
		return nil
	}
	return nil
}

func (m *appModel) resizeComponents() {
	contentH := m.contentHeight()
	modalW := min(max(56, m.width-12), 96)
	modalH := max(10, m.height-8)
	m.detailViewport.Width = max(20, modalW-6)
	m.detailViewport.Height = max(6, modalH-6)

	if m.isWide() {
		leftW := (m.width * 46) / 100
		rightW := m.width - leftW - 1
		m.taskLogView.Width = max(20, rightW-4)
		m.taskLogView.Height = max(6, contentH-8)
	} else {
		m.taskLogView.Width = max(20, m.width-4)
		m.taskLogView.Height = max(5, contentH/2-5)
	}
	loginInW := min(54, max(32, (m.width*72)/100-defaultQRBoxW-20))
	m.loginAccountIn.Width = loginInW
	m.loginPasswordIn.Width = loginInW
	m.loginPhoneIn.Width = loginInW
	m.loginSMSCodeIn.Width = loginInW
	m.syncTaskInspectorContent(false)
}

func (m *appModel) isWide() bool {
	return m.width >= 96
}

func (m *appModel) contentHeight() int {
	return max(12, m.height-3)
}

func (m *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.resizeComponents()
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case clearToastMsg:
		if m.toast.id == msg.id {
			m.toast = toastState{}
		}
		return m, nil

	case taskTickMsg:
		cmds := []tea.Cmd{m.tickTasksCmd()}
		if m.modal == modalNone {
			if acc, ok := m.activeAccount(); ok && (m.activeTab == tabTasks || m.runningTaskCount() > 0) {
				cmds = append(cmds, m.loadTasksCmd(acc.ID, m.tasksPage))
			}
		}
		return m, tea.Batch(cmds...)

	case accountsLoadedMsg:
		if msg.err != nil {
			return m, m.setToast(toastError, msg.err.Error())
		}
		hadAccounts := len(m.accounts) > 0
		m.syncAccounts(msg.accounts)
		m.accountsLoaded = true
		if len(m.accounts) == 0 && hadAccounts && m.activeTab == tabAccounts && m.modal == modalNone {
			m.prepareLoginInputs(loginPassword)
			return m, tea.Batch(textinput.Blink, m.startQRLoginCmd())
		}
		return m, nil

	case loginSuccessMsg:
		m.cancelQR()
		m.loginBusy = false
		m.modal = modalNone
		m.blurLoginInputs()
		m.coursesLoaded = false

		return m, tea.Batch(
			m.loadAccountsCmd(),
			m.setToast(toastSuccess, "登录成功 "+msg.name),
		)

	case loginErrMsg:
		m.loginBusy = false
		m.loginError = clean(msg.err.Error())
		return m, nil

	case qrStartedMsg:
		if msg.gen != m.qrGen || (m.modal != modalLogin && !m.isInlineLogin()) {
			return m, nil
		}
		m.qrLoading = false
		if msg.err != nil {
			m.qrError = clean(msg.err.Error())
			m.qrStatus = "二维码加载失败"
			return m, nil
		}
		m.qrSession = msg.session
		m.qrASCII = msg.ascii
		m.qrError = ""
		m.qrStatus = "学习通扫码登录"
		return m, m.pollQRCmd(msg.gen, msg.session)

	case qrPollMsg:
		if msg.gen != m.qrGen || (m.modal != modalLogin && !m.isInlineLogin()) {
			return m, nil
		}
		if msg.err != nil {
			m.qrError = clean(msg.err.Error())
			m.qrStatus = "扫码未完成"
			return m, nil
		}
		switch msg.status {
		case "confirmed":
			m.qrStatus = "已确认 正在保存会话"
			m.loginBusy = true
			return m, m.finalizeQRLoginCmd(m.qrSession)
		case "scanned":
			m.qrStatus = "已扫码 请在手机确认"
			return m, m.pollQRCmd(msg.gen, m.qrSession)
		case "pending":
			return m, m.pollQRCmd(msg.gen, m.qrSession)
		default:
			m.qrError = "二维码已失效"
			m.qrStatus = "请按 Ctrl+R 刷新"
			return m, nil
		}

	case smsSentMsg:
		m.loginBusy = false
		if msg.err != nil {
			m.loginError = clean(msg.err.Error())
			return m, nil
		}
		m.smsSession = msg.session
		m.smsSentPhone = msg.phone
		m.loginError = ""
		m.loginStatusText = "验证码已发送至 " + msg.phone
		m.loginFocus = 1
		m.loginPhoneIn.Blur()
		m.loginSMSCodeIn.SetValue("")
		m.loginSMSCodeIn.Focus()
		return m, textinput.Blink

	case accountDeletedMsg:
		m.deleteBusy = false
		if msg.err != nil {
			m.deleteError = clean(msg.err.Error())
			return m, nil
		}
		m.modal = modalNone
		m.coursesLoaded = false
		m.courses = nil
		m.courseSelected = make(map[string]bool)

		m.tasks = nil
		return m, tea.Batch(
			m.loadAccountsCmd(),
			m.setToast(toastSuccess, "已删除本地账号"),
		)

	case coursesLoadedMsg:
		m.coursesLoading = false
		if msg.err != nil {
			m.coursesErr = clean(msg.err.Error())
			return m, m.setToast(toastError, msg.err.Error())
		}
		m.coursesAccountID = msg.accountID
		m.courses = msg.courses
		m.coursesProc = msg.processing
		if m.coursesProc == nil {
			m.coursesProc = make(map[string]string)
		}
		m.coursesLoaded = true
		m.coursesErr = ""
		if m.courseCursor >= len(m.courses) {
			m.courseCursor = max(0, len(m.courses)-1)
		}
		return m, nil

	case courseDetailLoadedMsg:
		if msg.courseID != m.detailCourseID {
			return m, nil
		}
		m.detailLoading = false
		if msg.err != nil {
			m.detailErr = clean(msg.err.Error())
			return m, nil
		}
		m.detailData = msg.detail
		m.detailErr = ""
		m.detailViewport.SetContent(m.renderCourseDetailBody(msg.detail))
		m.detailViewport.GotoTop()
		return m, nil

	case taskCreatedMsg:
		m.startBusy = false
		if msg.err != nil {
			m.startErr = clean(msg.err.Error())
			return m, nil
		}
		m.modal = modalNone
		m.courseSelected = make(map[string]bool)
		m.tasksPage = 0
		m.activeTab = tabTasks
		var cmds []tea.Cmd
		cmds = append(cmds, m.setToast(toastSuccess, fmt.Sprintf("已启动 %s %s 任务", msg.title, labels[msg.kind])))
		if acc, ok := m.activeAccount(); ok {
			cmds = append(cmds, m.loadTasksCmd(acc.ID, 0))
		}
		return m, tea.Batch(cmds...)

	case tasksLoadedMsg:

		if msg.err != nil {
			m.tasksErr = clean(msg.err.Error())
			return m, nil
		}

		m.tasksPage = msg.page
		m.tasks = msg.rows
		m.tasksHasMore = msg.hasMore

		m.tasksErr = ""
		if m.taskCursor >= len(m.tasks) {
			m.taskCursor = max(0, len(m.tasks)-1)
		}
		if len(m.tasks) > 0 {
			selectedID := m.tasks[m.taskCursor].ID
			if m.taskInspectJSON {
				m.syncTaskInspectorContent(false)
			}
			return m, m.loadTaskLogsCmd(selectedID)
		}

		m.taskLogLines = nil
		m.taskLogView.SetContent("")
		return m, nil

	case taskLogsLoadedMsg:
		if len(m.tasks) == 0 || m.tasks[m.taskCursor].ID != msg.taskID {
			return m, nil
		}

		if msg.err != nil {
			m.taskLogErr = clean(msg.err.Error())
			return m, nil
		}
		m.taskLogErr = ""
		wasAtBottom := m.taskLogView.AtBottom() || len(m.taskLogLines) == 0
		m.taskLogLines = msg.lines
		if !m.taskInspectJSON {
			m.syncTaskInspectorContent(m.taskAutoFollow && wasAtBottom)
		}
		return m, nil

	case taskStoppedMsg:
		m.stopBusy = false
		if msg.err != nil {
			m.stopErr = clean(msg.err.Error())
			return m, nil
		}
		m.modal = modalNone
		var cmds []tea.Cmd
		cmds = append(cmds, m.setToast(toastInfo, "已发送停止指令"))
		if acc, ok := m.activeAccount(); ok {
			cmds = append(cmds, m.loadTasksCmd(acc.ID, m.tasksPage))
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.cancelQR()
			return m, tea.Quit
		}

		if m.modal != modalNone {
			return m.updateModal(msg)
		}

		if m.activeTab == tabCourses && m.courseFilterMode {
			return m.updateCourseFilter(msg)
		}

		switch msg.String() {
		case "tab":
			next := tabID((int(m.activeTab) + 1) % len(tabNames))
			return m, m.switchTab(next)
		case "shift+tab":
			prev := tabID((int(m.activeTab) - 1 + len(tabNames)) % len(tabNames))
			return m, m.switchTab(prev)
		}
		if m.isInlineLogin() {
			return m.updateLoginForm(msg, false)
		}
		if !(m.activeTab == tabTasks && m.taskFocusLogs) && !(m.activeTab == tabCourses && m.coursesLoading) {
			switch msg.String() {
			case "up", "k":
				return m, m.moveCursor(-1)
			case "down", "j":
				return m, m.moveCursor(1)
			}
		}
		switch msg.String() {
		case "q":
			m.cancelQR()
			return m, tea.Quit
		case "1":
			return m, m.switchTab(tabAccounts)
		case "2":
			return m, m.switchTab(tabCourses)
		case "3":
			return m, m.switchTab(tabTasks)
		case "4":
			return m, m.switchTab(tabSettings)
		}

		switch m.activeTab {
		case tabAccounts:
			return m.updateAccounts(msg)
		case tabCourses:
			return m.updateCourses(msg)
		case tabTasks:
			return m.updateTasks(msg)
		case tabSettings:
			return m.updateSettings(msg)
		}
	}
	return m, nil
}

func (m *appModel) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.modal != modalNone {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			if m.modal == modalCourseDetail {
				m.detailViewport.LineUp(3)
			}
		case tea.MouseButtonWheelDown:
			if m.modal == modalCourseDetail {
				m.detailViewport.LineDown(3)
			}
		}
		return m, nil
	}

	switch msg.Button {
	case tea.MouseButtonLeft:
		if msg.Action == tea.MouseActionPress && msg.Y == 0 {
			x := 0
			for _, t := range tabNames {
				w := lipgloss.Width(styleTabActive.Render(t.label))
				if msg.X >= x && msg.X < x+w {
					return m, m.switchTab(t.id)
				}
				x += w + 1
			}
		}
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		delta := 1
		if msg.Button == tea.MouseButtonWheelUp {
			delta = -1
		}
		if m.activeTab == tabTasks && m.taskFocusLogs {
			if delta < 0 {
				m.taskLogView.LineUp(3)
			} else {
				m.taskLogView.LineDown(3)
			}
			return m, nil
		}
		return m, m.moveCursor(delta)
	}
	return m, nil
}

func (m *appModel) moveCursor(delta int) tea.Cmd {
	var cursor *int
	var count int
	switch m.activeTab {
	case tabAccounts:
		cursor, count = &m.accountCursor, len(m.accounts)
	case tabCourses:
		cursor, count = &m.courseCursor, len(m.filteredCourses())
	case tabTasks:
		cursor, count = &m.taskCursor, len(m.tasks)
	case tabSettings:
		cursor, count = &m.settingCursor, m.settingRowCount()
	default:
		return nil
	}
	next := *cursor + delta
	if next < 0 || next >= count {
		return nil
	}
	*cursor = next
	if m.activeTab == tabTasks {
		if m.taskInspectJSON {
			m.syncTaskInspectorContent(false)
		}
		return m.loadTaskLogsCmd(m.tasks[next].ID)
	}
	return nil
}

func (m *appModel) updateModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.modal {
	case modalLogin:
		return m.updateLoginForm(msg, true)
	case modalDeleteAccount:
		return m.updateDeleteModal(msg)
	case modalCourseDetail:
		return m.updateCourseDetailModal(msg)
	case modalStartTask:
		return m.updateStartTaskModal(msg)
	case modalStopTask:
		return m.updateStopTaskModal(msg)
	case modalEditSetting:
		return m.updateEditSettingModal(msg)
	case modalEditAI:
		return m.updateEditAIModal(msg)
	}
	return m, nil
}

func (m *appModel) View() string {
	topBar := m.renderTopBar()

	var body string
	if m.modal != modalNone {
		body = m.renderModal()
	} else {
		switch m.activeTab {
		case tabAccounts:
			body = m.renderAccountsView()
		case tabCourses:
			body = m.renderCoursesView()
		case tabTasks:
			body = m.renderTasksView()
		case tabSettings:
			body = m.renderSettingsView()
		}
	}

	footer := m.renderFooter()

	return lipgloss.JoinVertical(
		lipgloss.Left,
		topBar,
		body,
		footer,
	)
}

func (m *appModel) renderTopBar() string {
	var tabParts []string
	for _, t := range tabNames {
		if t.id == m.activeTab {
			tabParts = append(tabParts, styleTabActive.Render(t.label))
		} else {
			tabParts = append(tabParts, styleTabInactive.Render(t.label))
		}
	}
	left := strings.Join(tabParts, " ")

	var rightParts []string
	if running := m.runningTaskCount(); running > 0 {
		rightParts = append(rightParts, styleBadgeInfo.Render(fmt.Sprintf("%s 运行中 %d", m.spinner.View(), running)))
	}
	if acc, ok := m.activeAccount(); ok {
		name := clean(acc.Name)
		phone := clean(acc.Account)
		info := "已登录"
		if name != "" {
			info += " " + name
		}
		if phone != "" && phone != name {
			info += " " + phone
		}
		rightParts = append(rightParts, styleBadgeSuccess.Render(truncateDisplay(info, max(16, m.width/2))))
	} else {
		rightParts = append(rightParts, styleAccountPillEmpty.Render("未登录"))
	}
	right := strings.Join(rightParts, " ")

	row := spread(left, right, m.width)
	rule := styleHeaderRule.Render(strings.Repeat("─", max(10, m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, row, rule)
}

func (m *appModel) renderFooter() string {
	var hints []string
	switch m.modal {
	case modalLogin:
		hints = []string{
			keyHint("←/→", "切换账密/短信"),
			keyHint("↑/↓", "切换输入"),
			keyHint("Enter", "登录"),
			keyHint("Ctrl+R", "刷新码"),
			keyHint("Esc", "关闭"),
		}
	case modalDeleteAccount:
		hints = []string{
			keyHint("Enter", "确认删除"),
			keyHint("Esc", "取消"),
		}
	case modalCourseDetail:
		hints = []string{
			keyHint("↑/↓", "滚动"),
			keyHint("s", "启动任务"),
			keyHint("Esc", "返回"),
		}
	case modalStartTask:
		if m.startConfirmStep {
			hints = []string{
				keyHint("←/→", "调整并发"),
				keyHint("Tab", "切换按钮"),
				keyHint("Enter", "确认"),
				keyHint("Esc", "返回"),
			}
		} else {
			hints = []string{
				keyHint("↑/↓", "选择类型"),
				keyHint("Enter", "下一步"),
				keyHint("Esc", "取消"),
			}
		}
	case modalStopTask:
		hints = []string{
			keyHint("←/→", "切换按钮"),
			keyHint("Enter", "确认"),
			keyHint("Esc", "取消"),
		}
	case modalEditSetting, modalEditAI:
		hints = []string{
			keyHint("↑/↓", "切换项"),
			keyHint("Enter", "保存"),
			keyHint("Esc", "取消"),
		}
	default:
		switch m.activeTab {
		case tabAccounts:
			if m.isInlineLogin() {
				hints = []string{
					keyHint("←/→", "切换账密/短信"),
					keyHint("↑/↓", "切换输入"),
					keyHint("Enter", "登录"),
					keyHint("Ctrl+R", "刷新码"),
					keyHint("Tab", "切页"),
					keyHint("Ctrl+C", "退出"),
				}
			} else {
				hints = []string{
					keyHint("↑/↓", "选择"),
					keyHint("Enter", "切换账号"),
					keyHint("a", "新增账号"),
					keyHint("d", "删除"),
					keyHint("←/→", "切页"),
					keyHint("q", "退出"),
				}
			}
		case tabCourses:
			if m.courseFilterMode {
				hints = []string{
					keyHint("Enter", "完成筛选"),
					keyHint("Esc", "清除筛选"),
				}
			} else {
				hints = []string{
					keyHint("↑/↓", "移动"),
					keyHint("Space", "勾选"),
					keyHint("a", "全选"),
					keyHint("Enter", "详情"),
					keyHint("s", "启动"),
					keyHint("/", "筛选"),
					keyHint("r", "刷新"),
					keyHint("←/→", "切页"),
					keyHint("q", "退出"),
				}
			}
		case tabTasks:
			if m.taskFocusLogs {
				hints = []string{
					keyHint("↑/↓", "滚动"),
					keyHint("←", "返回列表"),
					keyHint("Space", "跟随/暂停"),
					keyHint("v", "日志/JSON"),
					keyHint("q", "退出"),
				}
			} else {
				hints = []string{
					keyHint("↑/↓", "选择"),
					keyHint("→", "查看日志"),
					keyHint("v", "日志/JSON"),
					keyHint("x", "停止"),
					keyHint("[/]", "翻页"),
					keyHint("r", "刷新"),
					keyHint("q", "退出"),
				}
			}
		case tabSettings:
			hints = []string{
				keyHint("↑/↓", "选择"),
				keyHint("←/→", "调整数值"),
				keyHint("Enter", "编辑"),
				keyHint("Space", "启停AI"),
				keyHint("d", "删除AI"),
				keyHint("Tab", "切页"),
				keyHint("q", "退出"),
			}
		}
	}

	toast := ""
	if m.toast.text != "" {
		maxToast := max(12, m.width/3)
		switch m.toast.kind {
		case toastSuccess:
			toast = styleBadgeSuccess.Render(truncateDisplay(m.toast.text, maxToast))
		case toastError:
			toast = styleBadgeDanger.Render(truncateDisplay(m.toast.text, maxToast))
		default:
			toast = styleBadgeInfo.Render(truncateDisplay(m.toast.text, maxToast))
		}
	}

	hintBudget := m.width
	if toast != "" {
		hintBudget = max(20, m.width-lipgloss.Width(toast)-2)
	}
	left := formatKeyBar(hints, hintBudget)
	if toast == "" {
		return left
	}
	return spread(left, toast, m.width)
}

func (m *appModel) renderModal() string {
	var box string
	switch m.modal {
	case modalLogin:
		box = m.renderLoginCard()
	case modalDeleteAccount:
		box = m.renderDeleteModal()
	case modalCourseDetail:
		box = m.renderCourseDetailModal()
	case modalStartTask:
		box = m.renderStartTaskModal()
	case modalStopTask:
		box = m.renderStopTaskModal()
	case modalEditSetting:
		box = m.renderEditSettingModal()
	case modalEditAI:
		box = m.renderEditAIModal()
	}
	return lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center, box)
}

func (m *appModel) runningTaskCount() int {
	n := 0
	for _, t := range m.tasks {
		switch t.Status {
		case model.TaskStatusPending, model.TaskStatusRunning, model.TaskStatusStopping:
			n++
		}
	}
	return n
}

func (m *appModel) loadAccountsCmd() tea.Cmd {
	return func() tea.Msg {
		accounts, err := m.client.accounts()
		return accountsLoadedMsg{accounts: accounts, err: err}
	}
}

func (m *appModel) tickTasksCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return taskTickMsg{}
	})
}

type eofCancelReader struct {
	r     io.Reader
	onEOF func()
}

func (e *eofCancelReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) && e.onEOF != nil {
		e.onEOF()
	}
	return n, err
}

func (c *client) runMenu(ctx context.Context, input io.Reader, out io.Writer) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	m := newAppModel(runCtx, c)
	inTTY := false
	if f, ok := input.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		inTTY = true
	}
	outTTY := false
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		outTTY = true
	}

	programInput := input
	if !inTTY && input != nil {
		programInput = &eofCancelReader{r: input, onEOF: cancel}
	}

	opts := []tea.ProgramOption{
		tea.WithContext(runCtx),
		tea.WithInput(programInput),
		tea.WithOutput(out),
	}
	if inTTY && outTTY {
		opts = append(opts, tea.WithAltScreen(), tea.WithMouseCellMotion())
	} else {
		opts = append(opts, tea.WithoutRenderer())
		fmt.Fprintln(out, "Yatori")
	}

	p := tea.NewProgram(m, opts...)
	_, err := p.Run()
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, tea.ErrProgramKilled) || runCtx.Err() != nil {
		return nil
	}
	return err
}
