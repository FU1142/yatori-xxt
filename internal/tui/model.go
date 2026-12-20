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
	tabStatus
)

var tabNames = []struct {
	id    tabID
	key   string
	label string
}{
	{tabAccounts, "1", "账号"},
	{tabCourses, "2", "课程"},
	{tabTasks, "3", "任务"},
	{tabStatus, "4", "题库与状态"},
}

type modalKind int

const (
	modalNone modalKind = iota
	modalLogin
	modalDeleteAccount
	modalCourseDetail
	modalStartTask
	modalStopTask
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
	loginQR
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
		accountID string
		page      int
		rows      []model.TaskPO
		hasMore   bool
		err       error
	}
	taskLogsLoadedMsg struct {
		taskID string
		lines  []string
		err    error
	}
	taskStoppedMsg struct {
		taskID string
		err    error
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
	startBusy        bool
	startErr         string

	tasksAccountID string
	tasks          []model.TaskPO
	tasksPage      int
	tasksHasMore   bool
	tasksLoading   bool
	tasksLoaded    bool
	tasksErr       string
	taskCursor     int
	taskFocusLogs  bool
	taskLogID      string
	taskLogLines   []string
	taskLogErr     string
	taskLogView    viewport.Model

	stopTargetID    string
	stopTargetTitle string
	stopBusy        bool
	stopErr         string
}

func newAppModel(ctx context.Context, c *client) *appModel {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorPrimary)

	accIn := textinput.New()
	accIn.Placeholder = "输入手机号或超星账号"
	accIn.CharLimit = 256
	accIn.Width = 36

	passIn := textinput.New()
	passIn.Placeholder = "输入登录密码"
	passIn.EchoMode = textinput.EchoPassword
	passIn.EchoCharacter = '•'
	passIn.CharLimit = 1024
	passIn.Width = 36

	phoneIn := textinput.New()
	phoneIn.Placeholder = "输入 11 位手机号"
	phoneIn.CharLimit = 11
	phoneIn.Width = 36

	codeIn := textinput.New()
	codeIn.Placeholder = "输入 4-8 位短信验证码"
	codeIn.EchoMode = textinput.EchoPassword
	codeIn.EchoCharacter = '•'
	codeIn.CharLimit = 8
	codeIn.Width = 36

	delIn := textinput.New()
	delIn.Placeholder = "输入 DELETE 确认删除"
	delIn.CharLimit = 16
	delIn.Width = 32

	filterIn := textinput.New()
	filterIn.Placeholder = "按课程名或教师筛选…"
	filterIn.CharLimit = 64
	filterIn.Width = 32

	m := &appModel{
		client:          c,
		ctx:             ctx,
		width:           100,
		height:          30,
		activeTab:       tabAccounts,
		spinner:         sp,
		loginAccountIn:  accIn,
		loginPasswordIn: passIn,
		loginPhoneIn:    phoneIn,
		loginSMSCodeIn:  codeIn,
		deleteInput:     delIn,
		courseFilterIn:  filterIn,
		courseSelected:  make(map[string]bool),
		coursesProc:     make(map[string]string),
		detailViewport:  viewport.New(76, 18),
		taskLogView:     viewport.New(48, 16),
	}
	if accounts, err := c.accounts(); err == nil {
		m.syncAccounts(accounts)
		m.accountsLoaded = true
	}
	return m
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
	found := false
	for i, a := range accounts {
		if a.ID == m.client.activeID {
			found = true
			if m.accountCursor >= len(accounts) {
				m.accountCursor = i
			}
			break
		}
	}
	if !found {
		m.client.activeID = accounts[0].ID
		m.accountCursor = 0
	}
	if m.accountCursor >= len(accounts) {
		m.accountCursor = len(accounts) - 1
	}
	if m.accountCursor < 0 {
		m.accountCursor = 0
	}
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
	m.activeTab = tab
	m.courseFilterMode = false
	m.courseFilterIn.Blur()
	m.taskFocusLogs = false
	switch tab {
	case tabAccounts:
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
	case tabStatus:
		return nil
	}
	return nil
}

func (m *appModel) resizeComponents() {
	contentH := m.contentHeight()
	modalW := min(max(56, m.width-12), 96)
	modalH := max(10, m.height-10)
	m.detailViewport.Width = max(20, modalW-6)
	m.detailViewport.Height = max(6, modalH-6)

	if m.isWide() {
		leftW := (m.width * 48) / 100
		rightW := m.width - leftW - 1
		m.taskLogView.Width = max(20, rightW-4)
		m.taskLogView.Height = max(6, contentH-8)
	} else {
		m.taskLogView.Width = max(20, m.width-4)
		m.taskLogView.Height = max(5, contentH/2-5)
	}
}

func (m *appModel) isWide() bool {
	return m.width >= 96
}

func (m *appModel) contentHeight() int {
	h := m.height - 6
	if h < 10 {
		h = 10
	}
	return h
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
			if acc, ok := m.activeAccount(); ok && (m.activeTab == tabTasks || m.hasActiveTasks()) {
				cmds = append(cmds, m.loadTasksCmd(acc.ID, m.tasksPage))
			}
		}
		return m, tea.Batch(cmds...)

	case accountsLoadedMsg:
		if msg.err != nil {
			return m, m.setToast(toastError, msg.err.Error())
		}
		m.syncAccounts(msg.accounts)
		m.accountsLoaded = true
		return m, nil

	case loginSuccessMsg:
		m.cancelQR()
		m.loginBusy = false
		m.modal = modalNone
		m.coursesLoaded = false
		m.tasksLoaded = false
		return m, tea.Batch(
			m.loadAccountsCmd(),
			m.setToast(toastSuccess, "登录成功："+msg.name),
		)

	case loginErrMsg:
		m.loginBusy = false
		m.loginError = clean(msg.err.Error())
		return m, nil

	case qrStartedMsg:
		if msg.gen != m.qrGen || m.modal != modalLogin || m.loginMode != loginQR {
			return m, nil
		}
		m.loginBusy = false
		if msg.err != nil {
			m.loginError = clean(msg.err.Error())
			m.qrStatus = "二维码获取失败"
			return m, nil
		}
		m.qrSession = msg.session
		m.qrASCII = msg.ascii
		m.qrStatus = "请使用学习通 App 扫码登录"
		return m, m.pollQRCmd(msg.gen, msg.session)

	case qrPollMsg:
		if msg.gen != m.qrGen || m.modal != modalLogin || m.loginMode != loginQR {
			return m, nil
		}
		if msg.err != nil {
			m.loginError = clean(msg.err.Error())
			m.qrStatus = "扫码未完成，按 r 刷新二维码"
			return m, nil
		}
		switch msg.status {
		case "confirmed":
			m.qrStatus = "已确认，正在保存会话…"
			m.loginBusy = true
			return m, m.finalizeQRLoginCmd(m.qrSession)
		case "scanned":
			m.qrStatus = "已扫码，请在手机上点击确认"
			return m, m.pollQRCmd(msg.gen, m.qrSession)
		case "pending":
			return m, m.pollQRCmd(msg.gen, m.qrSession)
		default:
			m.loginError = "二维码已失效，请按 r 刷新"
			m.qrStatus = "二维码已失效"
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
		m.tasksLoaded = false
		m.tasks = nil
		return m, tea.Batch(
			m.loadAccountsCmd(),
			m.setToast(toastSuccess, "已删除本地账号及其任务记录"),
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
		cmds = append(cmds, m.setToast(toastSuccess, fmt.Sprintf("已启动《%s》的%s任务", msg.title, labels[msg.kind])))
		if acc, ok := m.activeAccount(); ok {
			cmds = append(cmds, m.loadTasksCmd(acc.ID, 0))
		}
		return m, tea.Batch(cmds...)

	case tasksLoadedMsg:
		m.tasksLoading = false
		if msg.err != nil {
			m.tasksErr = clean(msg.err.Error())
			return m, nil
		}
		m.tasksAccountID = msg.accountID
		m.tasksPage = msg.page
		m.tasks = msg.rows
		m.tasksHasMore = msg.hasMore
		m.tasksLoaded = true
		m.tasksErr = ""
		if m.taskCursor >= len(m.tasks) {
			m.taskCursor = max(0, len(m.tasks)-1)
		}
		if len(m.tasks) > 0 {
			selectedID := m.tasks[m.taskCursor].ID
			return m, m.loadTaskLogsCmd(selectedID)
		}
		m.taskLogID = ""
		m.taskLogLines = nil
		m.taskLogView.SetContent("")
		return m, nil

	case taskLogsLoadedMsg:
		if len(m.tasks) == 0 || m.tasks[m.taskCursor].ID != msg.taskID {
			return m, nil
		}
		m.taskLogID = msg.taskID
		if msg.err != nil {
			m.taskLogErr = clean(msg.err.Error())
			return m, nil
		}
		m.taskLogErr = ""
		atBottom := m.taskLogView.AtBottom() || len(m.taskLogLines) == 0
		m.taskLogLines = msg.lines
		m.taskLogView.SetContent(m.formatTaskLogs(msg.lines))
		if atBottom {
			m.taskLogView.GotoBottom()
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
		cmds = append(cmds, m.setToast(toastInfo, "已发送停止任务指令"))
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
		case "q":
			m.cancelQR()
			return m, tea.Quit
		case "tab":
			next := tabID((int(m.activeTab) + 1) % len(tabNames))
			return m, m.switchTab(next)
		case "shift+tab":
			prev := tabID((int(m.activeTab) - 1 + len(tabNames)) % len(tabNames))
			return m, m.switchTab(prev)
		case "1":
			return m, m.switchTab(tabAccounts)
		case "2":
			return m, m.switchTab(tabCourses)
		case "3":
			return m, m.switchTab(tabTasks)
		case "4":
			return m, m.switchTab(tabStatus)
		}

		switch m.activeTab {
		case tabAccounts:
			return m.updateAccounts(msg)
		case tabCourses:
			return m.updateCourses(msg)
		case tabTasks:
			return m.updateTasks(msg)
		case tabStatus:
			return m.updateStatus(msg)
		}
	}
	return m, nil
}

func (m *appModel) updateModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.modal {
	case modalLogin:
		return m.updateLoginModal(msg)
	case modalDeleteAccount:
		return m.updateDeleteModal(msg)
	case modalCourseDetail:
		return m.updateCourseDetailModal(msg)
	case modalStartTask:
		return m.updateStartTaskModal(msg)
	case modalStopTask:
		return m.updateStopTaskModal(msg)
	}
	return m, nil
}

func (m *appModel) View() string {
	header := m.renderHeader()
	tabs := m.renderTabs()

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
		case tabStatus:
			body = m.renderStatusView()
		}
	}

	toastBar := m.renderToast()
	footer := m.renderFooter()

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		tabs,
		body,
		toastBar,
		footer,
	)
}

func (m *appModel) renderHeader() string {
	left := styleBrandBadge.Render("✦ YATORI") + styleBrandSub.Render("学习通个人客户端")

	var rightParts []string
	if running := m.runningTaskCount(); running > 0 {
		rightParts = append(rightParts, styleRunningPill.Render(fmt.Sprintf("%s %d 任务运行中", m.spinner.View(), running)))
	}
	if acc, ok := m.activeAccount(); ok {
		label := clean(acc.Name)
		if label == "" {
			label = clean(acc.Account)
		}
		if school := clean(acc.SchoolName); school != "" {
			label += " · " + school
		}
		rightParts = append(rightParts, styleAccountPillActive.Render("● "+truncateDisplay(label, max(16, m.width/2-12))))
	} else {
		rightParts = append(rightParts, styleAccountPillEmpty.Render("○ 未登录"))
	}
	right := strings.Join(rightParts, " ")

	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *appModel) renderTabs() string {
	var parts []string
	for _, t := range tabNames {
		label := fmt.Sprintf("%s %s", t.key, t.label)
		if t.id == m.activeTab {
			parts = append(parts, styleTabActive.Render(label))
		} else {
			parts = append(parts, styleTabInactive.Render(label))
		}
	}
	row := strings.Join(parts, " ")
	rule := styleHeaderRule.Render(strings.Repeat("─", max(10, m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, row, rule)
}

func (m *appModel) renderToast() string {
	if m.toast.text == "" {
		return ""
	}
	switch m.toast.kind {
	case toastSuccess:
		return styleToastSuccess.Render("✓ " + truncateDisplay(m.toast.text, m.width-4))
	case toastError:
		return styleToastError.Render("✗ " + truncateDisplay(m.toast.text, m.width-4))
	default:
		return styleToastInfo.Render("ℹ " + truncateDisplay(m.toast.text, m.width-4))
	}
}

func (m *appModel) renderFooter() string {
	var hints []string
	switch m.modal {
	case modalLogin:
		hints = []string{
			keyHint("Tab", "切换登录方式/输入框"),
			keyHint("Enter", "确认"),
			keyHint("Esc", "取消"),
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
		hints = []string{
			keyHint("↑/↓", "选择类型"),
			keyHint("Enter", "确认"),
			keyHint("Esc", "取消"),
		}
	case modalStopTask:
		hints = []string{
			keyHint("y/Enter", "确认停止"),
			keyHint("Esc", "取消"),
		}
	default:
		switch m.activeTab {
		case tabAccounts:
			hints = []string{
				keyHint("↑/↓", "选择"),
				keyHint("Enter", "切换账号"),
				keyHint("a", "登录新账号"),
				keyHint("d", "删除账号"),
				keyHint("Tab", "切页"),
				keyHint("q", "退出"),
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
					keyHint("Space", "多选"),
					keyHint("Enter", "详情"),
					keyHint("s", "启动任务"),
					keyHint("/", "筛选"),
					keyHint("r", "刷新"),
					keyHint("q", "退出"),
				}
			}
		case tabTasks:
			if m.taskFocusLogs {
				hints = []string{
					keyHint("↑/↓", "滚动日志"),
					keyHint("g/G", "顶/底"),
					keyHint("Esc", "返回列表"),
					keyHint("q", "退出"),
				}
			} else {
				hints = []string{
					keyHint("↑/↓", "选择任务"),
					keyHint("Enter", "滚动日志"),
					keyHint("x", "停止任务"),
					keyHint("r", "刷新"),
					keyHint("[/]", "翻页"),
					keyHint("q", "退出"),
				}
			}
		case tabStatus:
			hints = []string{
				keyHint("Tab", "切换页面"),
				keyHint("1-4", "快速跳转"),
				keyHint("q", "退出"),
			}
		}
	}
	return formatKeyBar(hints, m.width)
}

func (m *appModel) renderModal() string {
	var box string
	switch m.modal {
	case modalLogin:
		box = m.renderLoginModal()
	case modalDeleteAccount:
		box = m.renderDeleteModal()
	case modalCourseDetail:
		box = m.renderCourseDetailModal()
	case modalStartTask:
		box = m.renderStartTaskModal()
	case modalStopTask:
		box = m.renderStopTaskModal()
	}
	return lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center, box)
}

func (m *appModel) hasActiveTasks() bool {
	return m.runningTaskCount() > 0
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
		fmt.Fprintln(out, "Yatori / 学习通个人客户端")
	}

	p := tea.NewProgram(m, opts...)
	_, err := p.Run()
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, tea.ErrProgramKilled) || runCtx.Err() != nil {
		return nil
	}
	return err
}
