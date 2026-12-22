package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/config"

	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"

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
	}
)

type modalKind int

const (
	modalNone modalKind = iota
	modalAccounts
	modalLogin
	modalDeleteAccount
	modalSettings
	modalStart
)

type loginMode int

const (
	loginPassword loginMode = iota
	loginSMS
)

type (
	loginResult struct {
		gen     int
		account accountpkg.EnsureLearningAccountInput
		err     error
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
		gen     int
		session *xxt.SMSLogin
		phone   string
		err     error
	}
	smsCooldownMsg struct {
		gen   int
		phone string
	}
)

type appModel struct {
	client        *client
	ctx           context.Context
	width, height int
	modal         modalKind
	notice        string
	spinner       spinner.Model
	accounts      []model.AccountPO
	accountCursor int
	loginForm
	coursesPane
	settingsForm
	workers sync.WaitGroup
	batch   *batchView
}

type loginForm struct {
	loginMode        loginMode
	loginAccountIn   textinput.Model
	loginPasswordIn  textinput.Model
	loginPhoneIn     textinput.Model
	loginSMSCodeIn   textinput.Model
	loginFocus       int
	loginBusy        bool
	loginStatusText  string
	loginError       string
	smsSession       *xxt.SMSLogin
	smsSentPhone     string
	smsCooldownUntil time.Time
	qrSession        *xxt.QRLogin
	qrASCII          string
	qrStatus         string
	qrError          string
	qrLoading        bool
	qrGen            int
	qrCtx            context.Context
	qrCancel         context.CancelFunc

	deleteTarget model.AccountPO
	deleteInput  textinput.Model

	deleteError string
	loginGen    int
}

func newInput(placeholder string, limit, width int, secret bool) textinput.Model {
	in := textinput.New()
	in.Cursor.SetMode(cursor.CursorHide)
	in.Placeholder, in.CharLimit, in.Width = placeholder, limit, width
	in.Prompt = "│ "
	if secret {
		in.EchoMode, in.EchoCharacter = textinput.EchoPassword, '*'
	}
	applyInputStyle(&in, false)
	return in
}

func newAppModel(ctx context.Context, c *client) *appModel {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = styleSecondary
	m := &appModel{client: c, ctx: ctx, width: 110, height: 32, spinner: sp}
	m.loginForm = loginForm{
		loginAccountIn:  newInput("请输入手机号", 256, 38, false),
		loginPasswordIn: newInput("输入登录密码", 1024, 38, true),
		loginPhoneIn:    newInput("请输入手机号", 11, 38, false),
		loginSMSCodeIn:  newInput("请输入验证码", 8, 38, true),
		deleteInput:     newInput("输入 DELETE 确认", 16, 32, false),
	}
	m.resetCourses()
	m.resizeComponents()
	m.reloadAccounts()
	return m
}

func (m *appModel) reloadAccounts() {
	rows, err := m.client.accounts()
	if err != nil {
		m.notice = err.Error()
		return
	}
	m.accounts = rows
	m.accountCursor = 0
	if len(rows) == 0 {
		m.modal = modalLogin
		m.prepareLoginInputs(loginPassword)
		return
	}
	for i, a := range rows {
		if a.ID == m.client.settings.ActiveID {
			m.accountCursor = i
			return
		}
	}
	settings := m.client.settings
	settings.ActiveID = rows[0].ID
	if err := m.client.saveSettings(settings); err != nil {
		m.notice = err.Error()
	}
}

func (m *appModel) activeAccount() (model.AccountPO, bool) {
	for _, a := range m.accounts {
		if a.ID == m.client.settings.ActiveID {
			return a, true
		}
	}
	return model.AccountPO{}, false
}

func (m *appModel) Init() tea.Cmd {
	if m.modal == modalLogin {
		return tea.Batch(m.spinner.Tick, m.startQRLoginCmd())
	}
	return tea.Batch(m.spinner.Tick, m.loadCatalog(false))
}

func (m *appModel) contentHeight() int { return max(1, m.height-4) }
func resizeInput(f *textinput.Model, w int) {
	f.Width = max(4, w)
	f.SetCursor(f.Position())
}

func (m *appModel) resizeComponents() {
	for _, f := range []*textinput.Model{&m.loginAccountIn, &m.loginPasswordIn, &m.loginPhoneIn, &m.loginSMSCodeIn, &m.deleteInput} {
		resizeInput(f, min(26, m.width-20))
	}
	resizeInput(&m.filter, m.searchWidth())
	m.resizeSettings()
}

func (m *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
		m.resizeComponents()
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(v)
		return m, cmd
	case tea.KeyMsg:
		if v.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case tea.MouseMsg:
		switch v.Button {
		case tea.MouseButtonWheelUp:
			if m.batch == nil {
				return m, nil
			}
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case tea.MouseButtonWheelDown:
			if m.batch == nil {
				return m, nil
			}
			msg = tea.KeyMsg{Type: tea.KeyDown}
		default:
			return m, nil
		}
	}
	if m.batch != nil {
		return m, m.updateBatch(msg)
	}
	switch v := msg.(type) {
	case loginResult, smsSentMsg, smsCooldownMsg, qrStartedMsg, qrPollMsg:
		if m.modal == modalLogin {
			return m, m.loginMessage(msg)
		}
		return m, nil
	case catalogMsg, detailMsg, detailDue, prefetchMsg:
		return m, m.courseMessage(msg)
	case tea.KeyMsg:
		key := v.String()
		m.notice = ""
		if key == "q" && (m.modal == modalNone && !m.searching || m.modal == modalAccounts || m.modal == modalLogin && len(m.accounts) == 0 && m.loginFocus == 0 && m.loginInputs()[0].Value() == "") {
			return m, tea.Quit
		}
		switch m.modal {
		case modalAccounts:
			return m, m.updateAccounts(key)
		case modalLogin:
			return m.updateLoginForm(v, len(m.accounts) > 0)
		case modalDeleteAccount:
			return m, m.updateDelete(v)
		case modalSettings:
			return m, m.updateSettings(v)
		case modalStart:
			return m, m.updateStart(key)
		}
		return m, m.updateCourses(v)
	}
	var cmd tea.Cmd
	switch {
	case m.modal == modalLogin:
		field := m.loginInputs()[m.loginFocus]
		*field, cmd = field.Update(msg)
	case m.modal == modalDeleteAccount:
		m.deleteInput, cmd = m.deleteInput.Update(msg)
	case m.modal == modalSettings:
		cmd = m.updateSettingsField(msg)
	case m.searching:
		cmd = m.updateFilter(msg)
	}
	return m, cmd
}

func (m *appModel) View() string {
	if m.width < 34 || m.height < 12 {
		return truncateDisplay("Yatori  请放大终端", m.width)
	}
	left := " " + styleBrandBadge.Render("Yatori")
	var right string
	if a, ok := m.activeAccount(); ok {
		name := accountName(a)
		if a.SchoolName != "" {
			name += " / " + clean(a.SchoolName)
		}
		right = styleAccountPillActive.Render("● "+truncateDisplay(name, max(4, m.width-16))) + " "
	} else {
		right = styleAccountPillEmpty.Render("○ 未登录") + " "
	}
	header := spread(left, right, m.width)
	body := ""
	var hints []string
	switch {
	case m.batch != nil:
		body, hints = m.batchView()
	case m.modal == modalLogin:
		body = m.renderLoginCard()
		hints = []string{
			keyHint("F1", "账密"),
			keyHint("F2", "短信"),
			keyHint("F5", "刷新码"),
			keyHint("Enter", "确认"),
			keyHint("Ctrl+C", "退出"),
		}
		if len(m.accounts) > 0 {
			hints = append(hints, keyHint("Esc", "返回"))
		}
	case m.modal == modalAccounts:
		body = m.renderAccountsView()
		hints = []string{
			keyHint("Enter", "切换"),
			keyHint("n", "新增"),
			keyHint("d", "删除"),
			keyHint("Esc", "返回"),
		}
	case m.modal == modalDeleteAccount:
		body = m.renderDeleteModal()
		hints = []string{
			keyHint("Enter", "确认删除"),
			keyHint("Esc", "取消"),
		}
	case m.modal == modalSettings:
		body, hints = m.settingsView()
	case m.modal == modalStart:
		body, hints = m.startView()
	default:
		body, hints = m.courseView()
	}
	body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center, body)
	var footer string
	if m.notice != "" {
		toast := styleToastWarn
		if m.notice == "已保存" {
			toast = styleToastSuccess
		}
		footer = toast.Render(truncateDisplay(m.notice, max(1, m.width-4)))
	} else {
		footer = formatKeyBar(hints, m.width-2)
	}
	return header + "\n" + styleHeaderRule.Render(strings.Repeat("─", m.width)) + "\n" + body + "\n\n " + footer
}

func move(pos, count int, key string) int {
	switch key {
	case "up":
		pos--
	case "down":
		pos++
	}
	return max(0, min(pos, count-1))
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
	m := newAppModel(runCtx, c)
	defer func() { cancel(); m.cancelQR(); m.stopRequests(); m.stopPrefetch(); m.workers.Wait() }()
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
