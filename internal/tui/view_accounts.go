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
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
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

func (m *appModel) updateAccounts(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "left", "h":
		return m, m.switchTab(tabSettings)
	case "right", "l":
		return m, m.switchTab(tabCourses)
	case "up", "k":
		if m.accountCursor > 0 {
			m.accountCursor--
		}
	case "down", "j":
		if m.accountCursor < len(m.accounts)-1 {
			m.accountCursor++
		}
	case "enter", " ":
		return m.activateSelectedAccount()
	case "a", "n":
		return m, m.openLoginModal(loginPassword)
	case "d", "delete":
		if len(m.accounts) == 0 {
			return m, m.setToast(toastInfo, "当前没有可删除的账号")
		}
		return m, m.openDeleteModal(m.accounts[m.accountCursor])
	case "r":
		return m, m.loadAccountsCmd()
	}
	return m, nil
}

func (m *appModel) activateSelectedAccount() (tea.Model, tea.Cmd) {
	if len(m.accounts) == 0 {
		return m, m.openLoginModal(loginPassword)
	}
	target := m.accounts[m.accountCursor]
	if target.ID != m.client.activeID {
		m.client.activeID = target.ID
		m.coursesLoaded = false
		m.courses = nil
		m.courseSelected = make(map[string]bool)
		m.tasksLoaded = false
		m.tasks = nil
		m.tasksPage = 0
		return m, tea.Batch(
			m.loadTasksCmd(target.ID, 0),
			m.setToast(toastSuccess, "已切换账号 "+clean(target.Name)),
		)
	}
	return m, m.setToast(toastInfo, "当前已使用该账号")
}

func (m *appModel) renderAccountsView() string {
	h := m.contentHeight()
	if len(m.accounts) == 0 {
		return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, m.renderLoginCard())
	}

	innerW := max(24, m.width-4)
	title := stylePanelTitle.Render(fmt.Sprintf("已保存账号 (%d)", len(m.accounts)))

	var lines []string
	lines = append(lines, title, styleHeaderRule.Render(strings.Repeat("─", innerW)))

	maxRows := max(1, h-5)
	start := 0
	if m.accountCursor >= maxRows {
		start = m.accountCursor - maxRows + 1
	}
	end := min(len(m.accounts), start+maxRows)

	for i := start; i < end; i++ {
		acc := m.accounts[i]
		selected := i == m.accountCursor
		isActive := acc.ID == m.client.activeID

		name := clean(acc.Name)
		if name == "" {
			name = clean(acc.Account)
		}
		school := clean(acc.SchoolName)
		accountStr := clean(acc.Account)

		badge := ""
		if isActive {
			badge = styleBadgeSuccess.Render("当前")
		}
		badgeW := lipgloss.Width(badge)

		meta := accountStr
		if school != "" {
			meta = school + "  " + accountStr
		}

		avail := innerW - 2 - badgeW - 2
		namePart := truncateDisplay(name, max(8, avail/2))
		metaPart := truncateDisplay(meta, max(8, avail-lipgloss.Width(namePart)-2))

		nameRendered := styleTextStrong.Render(namePart)
		if selected {
			nameRendered = styleAccent.Render(namePart)
		}
		rowText := nameRendered + "  " + styleMuted.Render(metaPart)
		if badge != "" {
			rowGap := max(1, innerW-2-lipgloss.Width(rowText)-badgeW)
			rowText = rowText + strings.Repeat(" ", rowGap) + badge
		}
		lines = append(lines, renderRow(selected, true, innerW, rowText))
	}

	return stylePanelFocused.Width(m.width - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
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
	m.modal = modalLogin
	m.loginBusy = false
	m.loginError = ""
	m.loginStatusText = ""
	m.smsSession = nil
	m.smsSentPhone = ""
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

func (m *appModel) currentLoginInputEmpty() bool {
	if m.loginMode == loginPassword {
		if m.loginFocus == 0 {
			return m.loginAccountIn.Value() == ""
		}
		return m.loginPasswordIn.Value() == ""
	}
	if m.loginFocus == 0 {
		return m.loginPhoneIn.Value() == ""
	}
	return m.loginSMSCodeIn.Value() == ""
}

func (m *appModel) updateLoginForm(msg tea.KeyMsg, isModal bool) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" && isModal {
		m.cancelQR()
		m.loginBusy = false
		m.blurLoginInputs()
		m.modal = modalNone
		return m, nil
	}
	if m.loginBusy {
		return m, nil
	}

	switch msg.String() {
	case "ctrl+r", "f5":
		return m, m.startQRLoginCmd()
	case "f1", "alt+1", "ctrl+left":
		return m, m.setLoginMode(loginPassword)
	case "f2", "alt+2", "ctrl+right":
		return m, m.setLoginMode(loginSMS)
	case "left":
		if m.currentLoginInputEmpty() {
			return m, m.setLoginMode(loginPassword)
		}
	case "right":
		if m.currentLoginInputEmpty() {
			return m, m.setLoginMode(loginSMS)
		}
	case "tab":
		if isModal {
			if m.loginMode == loginPassword {
				return m, m.setLoginMode(loginSMS)
			}
			return m, m.setLoginMode(loginPassword)
		}
	}

	switch m.loginMode {
	case loginPassword:
		switch msg.String() {
		case "down":
			if m.loginFocus == 0 {
				m.loginFocus = 1
				m.loginAccountIn.Blur()
				m.loginPasswordIn.Focus()
				return m, textinput.Blink
			}
			return m, nil
		case "up":
			if m.loginFocus == 1 {
				m.loginFocus = 0
				m.loginPasswordIn.Blur()
				m.loginAccountIn.Focus()
				return m, textinput.Blink
			}
			return m, nil
		case "enter":
			if m.loginFocus == 0 {
				m.loginFocus = 1
				m.loginAccountIn.Blur()
				m.loginPasswordIn.Focus()
				return m, textinput.Blink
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
			m.loginBusy = true
			m.loginStatusText = "正在验证账号密码"
			return m, m.passwordLoginCmd(account, password)
		}

		var cmd tea.Cmd
		if m.loginFocus == 0 {
			m.loginAccountIn, cmd = m.loginAccountIn.Update(msg)
		} else {
			m.loginPasswordIn, cmd = m.loginPasswordIn.Update(msg)
		}
		return m, cmd

	case loginSMS:
		switch msg.String() {
		case "down":
			if m.loginFocus == 0 {
				m.loginFocus = 1
				m.loginPhoneIn.Blur()
				m.loginSMSCodeIn.Focus()
				return m, textinput.Blink
			}
			return m, nil
		case "up":
			if m.loginFocus == 1 {
				m.loginFocus = 0
				m.loginSMSCodeIn.Blur()
				m.loginPhoneIn.Focus()
				return m, textinput.Blink
			}
			return m, nil
		case "enter":
			phone := strings.TrimSpace(m.loginPhoneIn.Value())
			if !phonePattern.MatchString(phone) {
				m.loginError = "手机号格式错误，请输入 11 位大陆手机号"
				return m, nil
			}
			if m.loginFocus == 0 || m.smsSession == nil || m.smsSentPhone != phone {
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
		if m.loginFocus == 0 {
			m.loginPhoneIn, cmd = m.loginPhoneIn.Update(msg)
		} else {
			m.loginSMSCodeIn, cmd = m.loginSMSCodeIn.Update(msg)
		}
		return m, cmd
	}

	return m, nil
}

const (
	defaultQRBoxW = 43
	defaultQRBoxH = 22
)

func (m *appModel) renderLoginCard() string {
	qrRaw := strings.TrimRight(m.qrASCII, "\n")
	qrBoxW := defaultQRBoxW
	qrBoxH := defaultQRBoxH
	if qrRaw != "" {
		qrLines := strings.Split(qrRaw, "\n")
		qrBoxH = max(defaultQRBoxH, len(qrLines))
		qrBoxW = max(defaultQRBoxW, lipgloss.Width(qrLines[0]))
	}

	availH := m.contentHeight()
	canShowQR := m.width >= qrBoxW+38+10 && availH >= qrBoxH+2
	if !canShowQR {
		compactW := min(max(38, m.width-8), 54)
		return styleModalBox.Padding(1, 2).Render(m.renderCompactRightLogin(compactW))
	}

	padX := 2
	padY := 0
	sepGap := "  "
	if m.width >= 130 {
		padX = 4
		sepGap = "    "
	}
	if availH >= qrBoxH+7 {
		padY = 2
	} else if availH >= qrBoxH+5 {
		padY = 1
	}

	innerBudget := min(124, max(qrBoxW+38+len(sepGap)*2+1, (m.width*72)/100)) - 2 - padX*2
	qrColW := qrBoxW
	if innerBudget > qrBoxW+56+len(sepGap)*2+1 {
		qrColW = qrBoxW + 4
	}
	rightColW := min(60, max(38, innerBudget-qrColW-len(sepGap)*2-1))

	statusText := m.qrStatus
	if statusText == "" {
		statusText = "学习通扫码登录"
	}
	var qrFooter string
	if m.qrError != "" {
		qrFooter = styleDanger.Render(truncateDisplay(m.qrError, qrColW))
	} else {
		qrFooter = styleMuted.Render(truncateDisplay(statusText, qrColW))
	}

	var qrBody string
	if qrRaw != "" {
		qrStyled := lipgloss.NewStyle().
			Background(lipgloss.Color("#FFFFFF")).
			Foreground(lipgloss.Color("#000000")).
			Render(qrRaw)
		qrBody = lipgloss.Place(qrColW, qrBoxH, lipgloss.Center, lipgloss.Center, qrStyled)
	} else if m.qrLoading {
		qrBody = lipgloss.Place(qrColW, qrBoxH, lipgloss.Center, lipgloss.Center, m.spinner.View()+" 正在获取二维码")
	} else {
		qrBody = lipgloss.Place(qrColW, qrBoxH, lipgloss.Center, lipgloss.Center, styleMuted.Render("二维码暂不可用"))
	}

	var leftCol string
	if qrBoxH+3+padY*2 > availH {
		leftCol = qrBody
	} else {
		leftCol = lipgloss.JoinVertical(
			lipgloss.Center,
			qrBody,
			qrFooter,
		)
	}

	rightCol := m.renderCompactRightLogin(rightColW)

	colH := min(availH-2-padY*2, max(lipgloss.Height(leftCol), lipgloss.Height(rightCol)))
	if colH < 1 {
		colH = 1
	}
	sepLines := make([]string, colH)
	for i := range sepLines {
		sepLines[i] = styleHeaderRule.Render("│")
	}
	sep := strings.Join(sepLines, "\n")

	body := lipgloss.JoinHorizontal(
		lipgloss.Center,
		leftCol,
		sepGap,
		sep,
		sepGap,
		rightCol,
	)

	cardBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorPrimary).
		Padding(padY, padX).
		MaxHeight(availH)

	return cardBox.Render(body)
}

func (m *appModel) renderCompactRightLogin(w int) string {
	pwTab := styleTabInactive.Render("账密登录")
	smsTab := styleTabInactive.Render("短信登录")
	if m.loginMode == loginPassword {
		pwTab = styleTabActive.Render("账密登录")
	} else {
		smsTab = styleTabActive.Render("短信登录")
	}

	var lines []string
	lines = append(lines,
		pwTab+" "+smsTab,
		styleHeaderRule.Render(strings.Repeat("─", w)),
		"",
	)

	inputW := max(20, w-2)
	switch m.loginMode {
	case loginPassword:
		accStyle := styleInputBlurred
		passStyle := styleInputBlurred
		if m.loginFocus == 0 {
			accStyle = styleInputFocused
		} else {
			passStyle = styleInputFocused
		}
		lines = append(lines,
			styleMuted.Render("手机号"),
			accStyle.Width(inputW).Render(m.loginAccountIn.View()),
			"",
			styleMuted.Render("密码"),
			passStyle.Width(inputW).Render(m.loginPasswordIn.View()),
		)
	case loginSMS:
		phoneStyle := styleInputBlurred
		codeStyle := styleInputBlurred
		if m.loginFocus == 0 {
			phoneStyle = styleInputFocused
		} else {
			codeStyle = styleInputFocused
		}
		lines = append(lines,
			styleMuted.Render("手机号（回车发送验证码）"),
			phoneStyle.Width(inputW).Render(m.loginPhoneIn.View()),
			"",
			styleMuted.Render("短信验证码"),
			codeStyle.Width(inputW).Render(m.loginSMSCodeIn.View()),
		)
	}

	if m.loginBusy {
		lines = append(lines, "", m.spinner.View()+" "+styleAccent.Render(m.loginStatusText))
	} else if m.loginStatusText != "" && m.loginMode == loginSMS {
		lines = append(lines, "", styleSuccess.Render(m.loginStatusText))
	}
	if m.loginError != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.loginError, w)))
	}

	return lipgloss.NewStyle().Width(w).Render(strings.Join(lines, "\n"))
}

func (m *appModel) passwordLoginCmd(account, password string) tea.Cmd {
	return func() tea.Msg {
		cache, err := m.client.taskManager.CheckLoginSession(m.ctx, config.User{
			AccountType: platform,
			Account:     account,
			Password:    password,
		})
		if err != nil {
			return loginErrMsg{err: localRemoteError(err)}
		}
		profile, err := m.client.loginProfile(m.ctx, cache)
		if err != nil {
			return loginErrMsg{err: err}
		}
		pass := password
		if err := m.client.saveAccount(account, &pass, profile, cache); err != nil {
			return loginErrMsg{err: err}
		}
		name := profile.DisplayName
		if name == "" {
			name = profile.LoginAccount
		}
		return loginSuccessMsg{name: name}
	}
}

func (m *appModel) sendSMSCmd(phone string) tea.Cmd {
	return func() tea.Msg {
		sms, err := xxt.NewSMSLogin()
		if err != nil {
			return smsSentMsg{err: localRemoteError(err)}
		}
		if err := sms.SendCode(m.ctx, phone); err != nil {
			return smsSentMsg{err: localRemoteError(err)}
		}
		return smsSentMsg{session: sms, phone: phone}
	}
}

func (m *appModel) smsLoginCmd(sms *xxt.SMSLogin, phone, code string) tea.Cmd {
	return func() tea.Msg {
		cache, err := sms.Login(m.ctx, phone, code)
		if err != nil {
			return loginErrMsg{err: localRemoteError(err)}
		}
		profile, err := m.client.loginProfile(m.ctx, cache)
		if err != nil {
			return loginErrMsg{err: err}
		}
		if err := m.client.saveAccount(profile.LoginAccount, nil, profile, cache); err != nil {
			return loginErrMsg{err: err}
		}
		name := profile.DisplayName
		if name == "" {
			name = profile.LoginAccount
		}
		return loginSuccessMsg{name: name}
	}
}

func (m *appModel) startQRLoginCmd() tea.Cmd {
	m.cancelQR()
	qrCtx, cancel := context.WithTimeout(m.ctx, 3*time.Minute)
	m.qrCancel = cancel
	gen := m.qrGen
	m.qrLoading = true
	m.qrError = ""
	m.qrStatus = "正在生成二维码"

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
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		if qr == nil {
			return qrPollMsg{gen: gen, err: errors.New("扫码会话已关闭")}
		}
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		status, err := qr.Poll(ctx)
		if err != nil {
			return qrPollMsg{gen: gen, err: localRemoteError(err)}
		}
		return qrPollMsg{gen: gen, status: status.Status}
	})
}

func (m *appModel) finalizeQRLoginCmd(qr *xxt.QRLogin) tea.Cmd {
	return func() tea.Msg {
		cache := qr.Cache()
		profile, err := m.client.loginProfile(m.ctx, cache)
		if err != nil {
			return loginErrMsg{err: err}
		}
		if err := m.client.saveAccount(profile.LoginAccount, nil, profile, cache); err != nil {
			return loginErrMsg{err: err}
		}
		name := profile.DisplayName
		if name == "" {
			name = profile.LoginAccount
		}
		return loginSuccessMsg{name: name}
	}
}

func (m *appModel) openDeleteModal(acc model.AccountPO) tea.Cmd {
	m.modal = modalDeleteAccount
	m.deleteTarget = acc
	m.deleteBusy = false
	m.deleteError = ""
	m.deleteInput.SetValue("")
	m.deleteInput.Focus()
	return textinput.Blink
}

func (m *appModel) updateDeleteModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		m.modal = modalNone
		m.deleteInput.Blur()
		return m, nil
	}
	if m.deleteBusy {
		return m, nil
	}
	if msg.String() == "enter" {
		if strings.TrimSpace(m.deleteInput.Value()) != "DELETE" {
			m.deleteError = "请输入大写的 DELETE 以确认删除"
			return m, nil
		}
		m.deleteBusy = true
		m.deleteError = ""
		id := m.deleteTarget.ID
		return m, func() tea.Msg {
			err := m.client.deleteAccount(id)
			return accountDeletedMsg{err: err}
		}
	}
	var cmd tea.Cmd
	m.deleteInput, cmd = m.deleteInput.Update(msg)
	return m, cmd
}

func (m *appModel) renderDeleteModal() string {
	boxW := min(max(46, m.width-18), 58)
	innerW := boxW - 6
	targetName := clean(m.deleteTarget.Name)
	if targetName == "" {
		targetName = clean(m.deleteTarget.Account)
	}

	var lines []string
	lines = append(lines,
		styleDanger.Render("删除本地账号"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleText.Render("即将删除账号：")+styleTextStrong.Render(truncateDisplay(targetName, innerW-14)),
		styleMuted.Render("此操作会清除该账号的本地会话及所有历史任务记录，且不可撤销。"),
		"",
		styleMuted.Render("请输入 DELETE 确认："),
		styleInputFocused.Width(innerW-2).Render(m.deleteInput.View()),
	)
	if m.deleteBusy {
		lines = append(lines, "", m.spinner.View()+" "+styleDanger.Render("正在删除"))
	}
	if m.deleteError != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.deleteError, innerW-2)))
	}
	return styleModalDanger.Width(boxW).Render(strings.Join(lines, "\n"))
}
