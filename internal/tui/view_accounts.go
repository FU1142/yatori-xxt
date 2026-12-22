package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/skip2/go-qrcode"
	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func renderCompactQR(content string) (string, error) {
	q, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		return "", err
	}
	q.DisableBorder = true
	bm := q.Bitmap()
	n := len(bm)
	if n == 0 {
		return "", errors.New("空二维码")
	}
	pad := 1
	size := n + pad*2
	darkAt := func(r, c int) bool {
		rr := r - pad
		cc := c - pad
		if rr < 0 || rr >= n || cc < 0 || cc >= n {
			return false
		}
		return bm[rr][cc]
	}
	var b strings.Builder
	for r := 0; r < size; r += 2 {
		for c := 0; c < size; c++ {
			top := darkAt(r, c)
			bot := false
			if r+1 < size {
				bot = darkAt(r+1, c)
			}
			switch {
			case top && bot:
				b.WriteString("█")
			case top && !bot:
				b.WriteString("▀")
			case !top && bot:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		if r+2 < size {
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

func accountName(a model.AccountPO) string {
	if name := strings.TrimSpace(clean(a.Name)); name != "" {
		return name
	}
	return clean(a.Account)
}

func (m *appModel) updateAccounts(key string) tea.Cmd {
	m.accountCursor = move(m.accountCursor, len(m.accounts), key)
	switch key {
	case "esc", "a":
		m.modal = modalNone
	case "n":
		return m.openLoginModal(loginPassword)
	case "enter", " ", "d", "delete":
		if len(m.accounts) == 0 {
			return nil
		}
		a := m.accounts[m.accountCursor]
		if key == "d" || key == "delete" {
			return m.openDeleteModal(a)
		}
		settings := m.client.settings
		settings.ActiveID = a.ID
		if err := m.client.saveSettings(settings); err != nil {
			m.notice = err.Error()
			return nil
		}
		m.modal = modalNone
		return m.loadCatalog(false)
	}
	return nil
}

func (m *appModel) renderAccountsView() string {
	w := min(m.width-6, 64)
	header := stylePanelTitle.Render("账号管理") + " " + styleBadgeMuted.Render(fmt.Sprintf("%d", len(m.accounts)))
	rows := []string{header, styleHeaderRule.Render(strings.Repeat("─", w-4))}
	start := max(0, m.accountCursor-m.contentHeight()+7)
	for i := start; i < min(len(m.accounts), start+m.contentHeight()-6); i++ {
		a := m.accounts[i]
		active := a.ID == m.client.settings.ActiveID
		rightText := ""
		if active {
			rightText = "当前"
		}
		avail := w - 6 - lipgloss.Width(rightText)
		if rightText != "" {
			avail -= 2
		}
		name := truncateDisplay(accountName(a), max(4, avail/2))
		acct := truncateDisplay(clean(a.Account), max(4, avail-lipgloss.Width(name)-2))
		left := []styledSpan{
			{text: name, plain: true, bold: active},
			{text: "  " + acct, fg: colorMuted},
		}
		if active {
			left = append([]styledSpan{{text: "● ", fg: colorSuccess, bold: true}}, left...)
		} else {
			left = append([]styledSpan{{text: "○ ", fg: colorSubtle}}, left...)
		}
		var right []styledSpan
		if active {
			right = []styledSpan{{text: rightText, fg: colorSuccess, bold: true}}
		}
		rows = append(rows, renderRow(i == m.accountCursor, left, right, w-4))
	}
	return stylePanelFocused.Width(w - 2).Render(strings.Join(rows, "\n"))
}

func (m *appModel) blurLoginInputs() {
	m.loginAccountIn.Blur()
	m.loginPasswordIn.Blur()
	m.loginPhoneIn.Blur()
	m.loginSMSCodeIn.Blur()
}

func (m *appModel) prepareLoginInputs(mode loginMode) {
	m.loginMode = mode
	m.loginError = ""
	m.loginStatusText = ""
	m.loginFocus = 0
	m.blurLoginInputs()
	if mode == loginPassword {
		m.loginAccountIn.Focus()
	} else {
		m.loginPhoneIn.Focus()
	}
}

func (m *appModel) openLoginModal(mode loginMode) tea.Cmd {
	m.cancelQR()
	m.loginGen++
	m.modal = modalLogin
	m.loginBusy = false
	m.loginError = ""
	m.loginStatusText = ""
	m.smsSession = nil
	m.smsSentPhone = ""
	m.smsCooldownUntil = time.Time{}
	m.loginAccountIn.SetValue("")
	m.loginPasswordIn.SetValue("")
	m.loginPhoneIn.SetValue("")
	m.loginSMSCodeIn.SetValue("")
	m.prepareLoginInputs(mode)
	return tea.Batch(textinput.Blink, m.startQRLoginCmd())
}

func (m *appModel) setLoginMode(mode loginMode) tea.Cmd {
	if m.loginMode == mode {
		return nil
	}
	m.prepareLoginInputs(mode)
	return textinput.Blink
}

func (m *appModel) cancelQR() {
	if m.qrCancel != nil {
		m.qrCancel()
		m.qrCancel = nil
	}
	m.qrGen++
	m.qrSession = nil
	m.qrASCII = ""
	m.qrStatus = ""
	m.qrError = ""
	m.qrLoading = false
}

func (m *appModel) loginInputs() [2]*textinput.Model {
	if m.loginMode == loginSMS {
		return [2]*textinput.Model{&m.loginPhoneIn, &m.loginSMSCodeIn}
	}
	return [2]*textinput.Model{&m.loginAccountIn, &m.loginPasswordIn}
}

func (m *appModel) focusLoginInput(index int) tea.Cmd {
	if index == m.loginFocus {
		return nil
	}
	fields := m.loginInputs()
	fields[m.loginFocus].Blur()
	m.loginFocus = index
	fields[index].Focus()
	return textinput.Blink
}

func (m *appModel) updateLoginForm(msg tea.KeyMsg, isModal bool) (tea.Model, tea.Cmd) {
	if m.loginBusy {
		return m, nil
	}
	if msg.String() == "esc" && isModal {
		m.cancelQR()
		m.loginGen++
		m.loginBusy = false
		m.blurLoginInputs()
		m.loginPasswordIn.Reset()
		m.loginSMSCodeIn.Reset()
		m.modal = modalNone
		return m, nil
	}

	field := m.loginInputs()[m.loginFocus]
	switch msg.String() {
	case "ctrl+r", "f5":
		return m, m.startQRLoginCmd()
	case "f1", "alt+1", "ctrl+left":
		return m, m.setLoginMode(loginPassword)
	case "f2", "alt+2", "ctrl+right":
		return m, m.setLoginMode(loginSMS)
	case "left":
		if field.Value() == "" {
			return m, m.setLoginMode(loginPassword)
		}
	case "right":
		if field.Value() == "" {
			return m, m.setLoginMode(loginSMS)
		}
	case "tab":
		return m, m.focusLoginInput(1 - m.loginFocus)
	case "down":
		return m, m.focusLoginInput(1)
	case "up":
		return m, m.focusLoginInput(0)
	case "enter":
		if m.loginMode == loginPassword {
			if m.loginFocus == 0 {
				return m, m.focusLoginInput(1)
			}
			account := strings.TrimSpace(m.loginAccountIn.Value())
			password := m.loginPasswordIn.Value()
			if account == "" {
				m.loginError = "请输入账号或手机号"
				return m, nil
			}
			if len(account) > 256 {
				m.loginError = "账号过长"
				return m, nil
			}
			if password == "" {
				m.loginError = "请输入密码"
				return m, nil
			}
			if len(password) > 1024 {
				m.loginError = "密码过长"
				return m, nil
			}
			m.loginError = ""
			m.cancelQR()
			m.loginBusy = true
			m.loginStatusText = "正在验证账号密码"
			return m, m.passwordLoginCmd(account, password)
		}

		phone := strings.TrimSpace(m.loginPhoneIn.Value())
		if !phonePattern.MatchString(phone) {
			m.loginError = "手机号格式错误，请输入 11 位大陆手机号"
			return m, nil
		}
		if m.loginFocus == 0 || m.smsSession == nil || m.smsSentPhone != phone {
			if m.loginFocus == 0 {
				if remaining := m.smsCooldownRemaining(phone); remaining > 0 {
					m.loginError = fmt.Sprintf("请等待 %d 秒后再发送验证码", remaining)
					return m, nil
				}
			}
			m.loginError = ""
			m.loginBusy = true
			m.loginStatusText = "正在发送短信验证码"
			return m, m.sendSMSCmd(phone)
		}
		code := strings.TrimSpace(m.loginSMSCodeIn.Value())
		if !codePattern.MatchString(code) {
			m.loginError = "验证码格式错误（需 4-8 位数字）"
			return m, nil
		}
		m.loginError = ""
		m.loginBusy = true
		m.loginStatusText = "正在校验短信验证码"
		return m, m.smsLoginCmd(m.smsSession, phone, code)
	}

	var cmd tea.Cmd
	*field, cmd = field.Update(msg)
	return m, cmd
}

const (
	defaultQRBoxW     = 43
	defaultQRBoxH     = 22
	smsResendInterval = 60 * time.Second
)

func (m *appModel) smsCooldownRemaining(phone string) int {
	if phone == "" || phone != m.smsSentPhone || m.smsCooldownUntil.IsZero() {
		return 0
	}
	remaining := time.Until(m.smsCooldownUntil)
	if remaining <= 0 {
		return 0
	}
	return int((remaining + time.Second - 1) / time.Second)
}

func (m *appModel) smsCooldownCmd(gen int, phone string) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return smsCooldownMsg{gen: gen, phone: phone}
	})
}

func (m *appModel) renderLoginCard() string {
	w := min(m.width-8, 38)
	tabNames := []string{"账密登录", "短信登录"}
	tabs := make([]string, len(tabNames))
	for i, name := range tabNames {
		if i == int(m.loginMode) {
			tabs[i] = styleTabActive.Render(name)
		} else {
			tabs[i] = styleTabInactive.Render(name)
		}
	}
	lines := []string{strings.Join(tabs, " "), styleHeaderRule.Render(strings.Repeat("─", w))}
	fieldLabels := [2]string{"账号", "密码"}
	if m.loginMode == loginSMS {
		fieldLabels = [2]string{"手机号", "验证码"}
	}
	boxed := m.contentHeight() >= 16 && w >= 24
	for i, f := range m.loginInputs() {
		focused := i == m.loginFocus
		prompt := "│ "
		if focused {
			prompt = "▎ "
		}
		if boxed {
			lines = append(lines, "")
			label := styleMuted.Render("  " + fieldLabels[i])
			if focused {
				label = styleAccent.Render("  " + fieldLabels[i])
			}
			box := styleInputBlurred
			if focused {
				box = styleInputFocused
			}
			lines = append(lines, label, box.Width(w-2).Render(renderInputView(*f, prompt, focused, max(8, w-4))))
		} else {
			if m.contentHeight() >= 13 {
				lines = append(lines, "")
			}
			label := styleMuted.Render(padRight(fieldLabels[i], 8))
			if focused {
				label = styleAccent.Render(padRight(fieldLabels[i], 8))
			}
			lines = append(lines, label+renderInputView(*f, prompt, focused, max(8, w-8)))
		}
	}
	if m.contentHeight() >= 13 {
		lines = append(lines, "")
	}
	switch {
	case m.loginBusy:
		lines = append(lines, renderLoading(m.spinner, m.loginStatusText, w))
	case m.loginError != "":
		lines = append(lines, styleDanger.Render(truncateDisplay(m.loginError, w)))
	case m.loginMode == loginSMS:
		if remaining := m.smsCooldownRemaining(m.loginPhoneIn.Value()); remaining > 0 {
			lines = append(lines, styleMuted.Render(fmt.Sprintf("验证码已发送，请等待 %d 秒后再发送", remaining)))
		} else if m.smsSentPhone != "" && m.smsSentPhone == m.loginPhoneIn.Value() {
			lines = append(lines, styleSuccess.Render("验证码已发送"))
		} else {
			lines = append(lines, styleMuted.Render("回车发送验证码"))
		}
	}
	form := lipgloss.NewStyle().Width(w).Render(strings.Join(lines, "\n"))
	qrW, qrH := max(defaultQRBoxW, lipgloss.Width(m.qrASCII)), max(defaultQRBoxH, lipgloss.Height(m.qrASCII))
	if m.width < qrW+w+9 || m.contentHeight() < qrH+2 {
		return stylePanelFocused.Render(form)
	}
	var qr string
	if m.qrLoading {
		qr = renderLoading(m.spinner, "正在获取二维码", qrW)
	} else if m.qrASCII != "" {
		qr = lipgloss.NewStyle().Background(lipgloss.Color("#FFFFFF")).Foreground(lipgloss.Color("#000000")).Render(m.qrASCII)
	} else if m.qrError != "" {
		qr = styleDanger.Render(truncateDisplay(m.qrError, qrW))
	}
	left := lipgloss.Place(qrW, qrH, lipgloss.Center, lipgloss.Center, qr)
	if m.contentHeight() >= qrH+3 {
		status := styleSecondary.Render(truncateDisplay(m.qrStatus, qrW))
		if m.qrStatus == "请在手机确认" {
			status = styleSuccess.Render(truncateDisplay(m.qrStatus, qrW))
		}
		if m.qrError != "" && m.qrASCII != "" {
			status = styleDanger.Render(truncateDisplay(m.qrError, qrW))
		}
		left = lipgloss.JoinVertical(lipgloss.Center, left, status)
	}
	return stylePanelFocused.Render(lipgloss.JoinHorizontal(lipgloss.Center, left, "   ", form))
}

func (m *appModel) passwordLoginCmd(account, password string) tea.Cmd {
	return m.loginCmd(account, &password, func(ctx context.Context) (*xxtapi.Session, error) {
		session := xxt.NewSession(account, password)
		return session, m.client.login(ctx, session)
	})
}

func (m *appModel) loginCmd(account string, password *string, login func(context.Context) (*xxtapi.Session, error)) tea.Cmd {
	gen := m.loginGen
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		cache, err := login(ctx)
		if err != nil {
			return loginResult{gen: gen, err: localRemoteError(err)}
		}
		profile, err := m.client.loginProfile(ctx, cache)
		if err != nil {
			return loginResult{gen: gen, err: err}
		}
		if account == "" {
			account = profile.LoginAccount
		}
		return loginResult{gen: gen, account: accountpkg.EnsureLearningAccountInput{LoginAccount: account, Password: password, PlatformUserID: profile.PlatformUserID, Name: profile.DisplayName, AvatarURL: profile.AvatarURL, SchoolName: profile.SchoolName, Cookies: cache.GetCookies()}}
	}
}

func (m *appModel) sendSMSCmd(phone string) tea.Cmd {
	gen := m.loginGen
	return func() tea.Msg {
		sms, err := xxt.NewSMSLogin()
		if err != nil {
			return smsSentMsg{gen: gen, err: localRemoteError(err)}
		}
		if err := sms.SendCode(m.ctx, phone); err != nil {
			return smsSentMsg{gen: gen, err: localRemoteError(err)}
		}
		return smsSentMsg{gen: gen, session: sms, phone: phone}
	}
}

func (m *appModel) smsLoginCmd(sms *xxt.SMSLogin, phone, code string) tea.Cmd {
	return m.loginCmd("", nil, func(ctx context.Context) (*xxtapi.Session, error) { return sms.Login(ctx, phone, code) })
}

func (m *appModel) startQRLoginCmd() tea.Cmd {
	m.cancelQR()
	qrCtx, cancel := context.WithTimeout(m.ctx, 3*time.Minute)
	m.qrCtx, m.qrCancel = qrCtx, cancel
	gen := m.qrGen
	m.qrLoading = true
	m.qrError = ""
	m.qrStatus = "学习通扫码登录"

	return func() tea.Msg {
		qr, err := xxt.NewQRLogin(qrCtx)
		if err != nil {
			return qrStartedMsg{gen: gen, err: localRemoteError(err)}
		}
		ascii, err := renderCompactQR(qr.Content())
		if err != nil {
			return qrStartedMsg{gen: gen, err: err}
		}
		return qrStartedMsg{
			session: qr,
			ascii:   ascii,
			gen:     gen,
		}
	}
}

func (m *appModel) pollQRCmd(gen int, qr *xxt.QRLogin) tea.Cmd {
	parent := m.qrCtx
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		if parent.Err() == context.Canceled {
			return nil
		}
		if qr == nil {
			return qrPollMsg{gen: gen, err: errors.New("扫码会话已关闭")}
		}
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		status, err := qr.Poll(ctx)
		if err != nil {
			return qrPollMsg{gen: gen, err: localRemoteError(err)}
		}
		return qrPollMsg{gen: gen, status: status.Status}
	})
}

func (m *appModel) loginMessage(message tea.Msg) tea.Cmd {
	switch msg := message.(type) {
	case loginResult:
		if msg.gen != m.loginGen {
			return nil
		}
		m.loginBusy = false
		if msg.err != nil {
			m.loginError = msg.err.Error()
			return nil
		}
		if err := m.client.saveAccount(msg.account); err != nil {
			m.loginError = err.Error()
			return nil
		}
		m.loginGen++
		m.cancelQR()
		m.blurLoginInputs()
		m.loginPasswordIn.Reset()
		m.loginSMSCodeIn.Reset()
		m.modal = modalNone
		m.reloadAccounts()
		return m.loadCatalog(false)
	case qrStartedMsg:
		if msg.gen != m.qrGen {
			return nil
		}
		m.qrLoading = false
		if msg.err != nil {
			m.qrError = msg.err.Error()
			m.qrStatus = ""
			return nil
		}
		m.qrSession, m.qrASCII, m.qrStatus = msg.session, msg.ascii, "学习通扫码登录"
		return m.pollQRCmd(msg.gen, msg.session)
	case qrPollMsg:
		if msg.gen != m.qrGen {
			return nil
		}
		if msg.err != nil {
			m.qrError = msg.err.Error()
			m.qrStatus = ""
			return nil
		}
		switch msg.status {
		case "confirmed":
			m.loginBusy = true
			m.loginStatusText = "正在登录"
			qr := m.qrSession
			return m.loginCmd("", nil, func(context.Context) (*xxtapi.Session, error) { return qr.Cache(), nil })
		case "scanned":
			m.qrStatus = "请在手机确认"
		case "pending":
		default:
			m.qrError = "二维码已失效，按 F5 刷新"
			return nil
		}
		return m.pollQRCmd(msg.gen, m.qrSession)
	case smsSentMsg:
		if msg.gen != m.loginGen {
			return nil
		}
		m.loginBusy = false
		if msg.err != nil {
			m.loginError = msg.err.Error()
			return nil
		}
		m.smsSession, m.smsSentPhone = msg.session, msg.phone
		m.smsCooldownUntil = time.Now().Add(smsResendInterval)
		m.loginStatusText = "验证码已发送"
		m.loginSMSCodeIn.Reset()
		return tea.Batch(m.focusLoginInput(1), m.smsCooldownCmd(msg.gen, msg.phone))
	case smsCooldownMsg:
		if msg.gen != m.loginGen || msg.phone != m.smsSentPhone || m.smsCooldownUntil.IsZero() {
			return nil
		}
		if m.smsCooldownRemaining(msg.phone) > 0 {
			return m.smsCooldownCmd(msg.gen, msg.phone)
		}
		m.smsCooldownUntil = time.Time{}
	}
	return nil
}

func (m *appModel) openDeleteModal(acc model.AccountPO) tea.Cmd {
	m.modal = modalDeleteAccount
	m.deleteTarget = acc

	m.deleteError = ""
	m.deleteInput.SetValue("")
	m.deleteInput.Focus()
	return textinput.Blink
}

func (m *appModel) updateDelete(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.modal = modalAccounts
		m.deleteInput.Blur()
	case "enter":
		if m.deleteInput.Value() != "DELETE" {
			m.deleteError = "请输入 DELETE"
			return nil
		}
		if err := m.client.deleteAccount(m.deleteTarget.ID); err != nil {
			m.deleteError = err.Error()
			return nil
		}
		m.modal = modalNone
		m.reloadAccounts()
		if len(m.accounts) == 0 {
			m.resetCourses()
			return m.openLoginModal(loginPassword)
		}
		return m.loadCatalog(false)
	default:
		var cmd tea.Cmd
		m.deleteInput, cmd = m.deleteInput.Update(msg)
		return cmd
	}
	return nil
}

func (m *appModel) renderDeleteModal() string {
	w := min(m.width-6, 52)
	inner := w - 4
	var inputView string
	if m.contentHeight() >= 11 && inner >= 20 {
		inputView = styleInputFocused.BorderForeground(colorDanger).Width(inner - 2).Render(renderInputView(m.deleteInput, "▎ ", true, max(8, inner-4)))
	} else {
		inputView = renderInputView(m.deleteInput, "▎ ", true, max(8, inner))
	}
	lines := []string{
		styleBadgeDanger.Render("删除本地账号"),
		styleTextStrong.Render(truncateDisplay(accountName(m.deleteTarget), inner)),
		"",
		inputView,
	}
	if m.deleteError != "" {
		lines = append(lines, styleDanger.Render(truncateDisplay(m.deleteError, inner)))
	}
	return stylePanelDanger.Width(w - 2).Render(strings.Join(lines, "\n"))
}
