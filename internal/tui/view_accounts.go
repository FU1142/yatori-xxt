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

func (m *appModel) updateAccounts(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.accountCursor > 0 {
			m.accountCursor--
		}
	case "down", "j":
		if m.accountCursor < len(m.accounts)-1 {
			m.accountCursor++
		}
	case "enter":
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
				m.setToast(toastSuccess, "已切换账号："+clean(target.Name)),
			)
		}
		return m, m.setToast(toastInfo, "当前已使用该账号")
	case "a", "n", "l":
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

func (m *appModel) renderAccountsView() string {
	h := m.contentHeight()
	if len(m.accounts) == 0 {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		empty := renderEmptyState(
			"✦",
			"尚未登录学习通账号",
			"按 a 或 Enter 打开登录窗口（支持密码 / 扫码 / 短信登录）",
			m.width-6,
			h-4,
		)
		return panel.Render(empty)
	}

	if m.isWide() {
		leftW := (m.width * 52) / 100
		rightW := m.width - leftW - 1
		left := m.renderAccountListPanel(leftW, h)
		right := m.renderAccountDetailPanel(rightW, h)
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}
	return m.renderAccountListPanel(m.width, h)
}

func (m *appModel) renderAccountListPanel(w, h int) string {
	innerW := max(20, w-4)
	title := stylePanelTitle.Render(fmt.Sprintf("已保存账号 (%d)", len(m.accounts)))
	addHint := styleMuted.Render("按 a 添加新账号")
	gap := max(1, innerW-lipgloss.Width(title)-lipgloss.Width(addHint))
	header := title + strings.Repeat(" ", gap) + addHint

	var lines []string
	lines = append(lines, header, styleHeaderRule.Render(strings.Repeat("─", innerW)))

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
			badge = styleBadgeSuccess.Render("● 当前")
		}
		badgeW := lipgloss.Width(badge)

		meta := accountStr
		if school != "" {
			meta = school + " · " + accountStr
		}

		avail := innerW - 2 - badgeW - 2
		namePart := truncateDisplay(name, max(8, avail/2))
		metaPart := truncateDisplay(meta, max(8, avail-lipgloss.Width(namePart)-2))

		rowText := styleTextStrong.Render(namePart) + "  " + styleMuted.Render(metaPart)
		if badge != "" {
			rowGap := max(1, innerW-2-lipgloss.Width(rowText)-badgeW)
			rowText = rowText + strings.Repeat(" ", rowGap) + badge
		}
		lines = append(lines, renderRow(selected, innerW, rowText))
	}

	content := strings.Join(lines, "\n")
	return stylePanelFocused.Width(w - 2).Height(h - 2).Render(content)
}

func (m *appModel) renderAccountDetailPanel(w, h int) string {
	innerW := max(20, w-4)
	acc := m.accounts[m.accountCursor]
	isActive := acc.ID == m.client.activeID

	name := clean(acc.Name)
	if name == "" {
		name = "未命名用户"
	}
	school := clean(acc.SchoolName)
	if school == "" {
		school = "未获取学校"
	}

	status := styleBadgeMuted.Render("○ 未激活（按 Enter 切换）")
	if isActive {
		status = styleBadgeSuccess.Render("● 当前使用中")
	}

	var lines []string
	lines = append(lines,
		stylePanelTitle.Render("账号详情"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleTextStrong.Render(truncateDisplay(name, innerW)),
		status,
		"",
		styleMuted.Render("学校名称  ")+styleText.Render(truncateDisplay(school, innerW-10)),
		styleMuted.Render("登录账号  ")+styleText.Render(truncateDisplay(clean(acc.Account), innerW-10)),
		styleMuted.Render("保存时间  ")+styleText.Render(acc.CreatedAt.Format("2006-01-02 15:04")),
		"",
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		styleSectionTitle.Render("快捷操作"),
		"",
		"  "+keyHint("Enter", "设为当前活动账号"),
		"  "+keyHint("a", "登录 / 添加新账号（密码·扫码·短信）"),
		"  "+keyHint("2", "前往课程列表与启动任务"),
		"  "+keyHint("d", "删除此本地账号及任务记录"),
	)

	return stylePanel.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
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
	return m.setLoginMode(mode)
}

func (m *appModel) setLoginMode(mode loginMode) tea.Cmd {
	m.cancelQR()
	m.loginMode = mode
	m.loginError = ""
	m.loginStatusText = ""
	m.loginFocus = 0
	m.loginAccountIn.Blur()
	m.loginPasswordIn.Blur()
	m.loginPhoneIn.Blur()
	m.loginSMSCodeIn.Blur()

	switch mode {
	case loginPassword:
		m.loginAccountIn.Focus()
		return textinput.Blink
	case loginQR:
		return m.startQRLoginCmd()
	case loginSMS:
		m.loginPhoneIn.Focus()
		return textinput.Blink
	}
	return nil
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
}

func (m *appModel) updateLoginModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		m.cancelQR()
		m.loginBusy = false
		m.modal = modalNone
		return m, nil
	}
	if m.loginBusy {
		return m, nil
	}

	switch msg.String() {
	case "f1", "alt+1":
		return m, m.setLoginMode(loginPassword)
	case "f2", "alt+2":
		return m, m.setLoginMode(loginQR)
	case "f3", "alt+3":
		return m, m.setLoginMode(loginSMS)
	case "ctrl+left":
		prev := loginMode((int(m.loginMode) + 2) % 3)
		return m, m.setLoginMode(prev)
	case "ctrl+right":
		next := loginMode((int(m.loginMode) + 1) % 3)
		return m, m.setLoginMode(next)
	}

	switch m.loginMode {
	case loginQR:
		switch msg.String() {
		case "left", "shift+tab":
			return m, m.setLoginMode(loginPassword)
		case "right", "tab":
			return m, m.setLoginMode(loginSMS)
		case "r", "enter":
			return m, m.startQRLoginCmd()
		}
		return m, nil

	case loginPassword:
		switch msg.String() {
		case "tab", "down":
			if m.loginFocus == 0 {
				m.loginFocus = 1
				m.loginAccountIn.Blur()
				m.loginPasswordIn.Focus()
				return m, textinput.Blink
			}
			if msg.String() == "tab" {
				return m, m.setLoginMode(loginQR)
			}
			return m, nil
		case "shift+tab", "up":
			if m.loginFocus == 1 {
				m.loginFocus = 0
				m.loginPasswordIn.Blur()
				m.loginAccountIn.Focus()
				return m, textinput.Blink
			}
			if msg.String() == "shift+tab" {
				return m, m.setLoginMode(loginSMS)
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
			m.loginStatusText = "正在验证账号密码…"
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
		case "tab", "down":
			if m.loginFocus == 0 {
				m.loginFocus = 1
				m.loginPhoneIn.Blur()
				m.loginSMSCodeIn.Focus()
				return m, textinput.Blink
			}
			if msg.String() == "tab" {
				return m, m.setLoginMode(loginPassword)
			}
			return m, nil
		case "shift+tab", "up":
			if m.loginFocus == 1 {
				m.loginFocus = 0
				m.loginSMSCodeIn.Blur()
				m.loginPhoneIn.Focus()
				return m, textinput.Blink
			}
			if msg.String() == "shift+tab" {
				return m, m.setLoginMode(loginQR)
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
				m.loginStatusText = "正在发送短信验证码…"
				return m, m.sendSMSCmd(phone)
			}
			code := strings.TrimSpace(m.loginSMSCodeIn.Value())
			if !codePattern.MatchString(code) {
				m.loginError = "验证码格式错误（需 4-8 位数字）"
				return m, nil
			}
			m.loginError = ""
			m.loginBusy = true
			m.loginStatusText = "正在校验短信验证码…"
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

func (m *appModel) renderLoginModal() string {
	boxW := min(max(48, m.width-16), 64)
	innerW := boxW - 6

	modeLabels := []struct {
		mode  loginMode
		label string
	}{
		{loginPassword, "F1 密码登录"},
		{loginQR, "F2 扫码登录"},
		{loginSMS, "F3 短信登录"},
	}
	var tabs []string
	for _, item := range modeLabels {
		if item.mode == m.loginMode {
			tabs = append(tabs, styleTabActive.Render(item.label))
		} else {
			tabs = append(tabs, styleTabInactive.Render(item.label))
		}
	}

	var lines []string
	lines = append(lines,
		stylePanelTitle.Render("登录学习通账号"),
		"",
		strings.Join(tabs, " "),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
	)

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
			styleMuted.Render("账号 / 手机号"),
			accStyle.Width(innerW-2).Render(m.loginAccountIn.View()),
			"",
			styleMuted.Render("登录密码"),
			passStyle.Width(innerW-2).Render(m.loginPasswordIn.View()),
			"",
			styleMuted.Render("按 Enter 切换/提交，Tab 可切换到扫码登录"),
		)

	case loginQR:
		if m.qrASCII != "" {
			qrFrame := lipgloss.NewStyle().
				Background(lipgloss.Color("#FFFFFF")).
				Foreground(lipgloss.Color("#000000")).
				Padding(0, 1).
				Render(strings.TrimRight(m.qrASCII, "\n"))
			lines = append(lines, lipgloss.PlaceHorizontal(innerW, lipgloss.Center, qrFrame), "")
		} else if m.loginBusy {
			lines = append(lines, m.spinner.View()+" "+styleText.Render("正在获取登录二维码…"), "")
		}
		statusLine := m.qrStatus
		if statusLine != "" {
			if m.loginBusy || m.qrSession != nil {
				statusLine = m.spinner.View() + " " + statusLine
			}
			lines = append(lines, lipgloss.PlaceHorizontal(innerW, lipgloss.Center, styleAccent.Render(statusLine)))
		}
		lines = append(lines, lipgloss.PlaceHorizontal(innerW, lipgloss.Center, styleMuted.Render("按 r 刷新二维码 · ←/→ 切换登录方式")))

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
			phoneStyle.Width(innerW-2).Render(m.loginPhoneIn.View()),
			"",
			styleMuted.Render("短信验证码"),
			codeStyle.Width(innerW-2).Render(m.loginSMSCodeIn.View()),
		)
	}

	if m.loginBusy && m.loginMode != loginQR {
		lines = append(lines, "", m.spinner.View()+" "+styleAccent.Render(m.loginStatusText))
	} else if m.loginStatusText != "" && m.loginMode == loginSMS {
		lines = append(lines, "", styleSuccess.Render("✓ "+m.loginStatusText))
	}
	if m.loginError != "" {
		lines = append(lines, "", styleDanger.Render("✗ "+truncateDisplay(m.loginError, innerW-2)))
	}

	return styleModalBox.Width(boxW).Render(strings.Join(lines, "\n"))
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
	m.loginBusy = true
	m.loginError = ""
	m.qrStatus = "正在生成二维码…"

	return func() tea.Msg {
		qr, err := xxt.NewQRLogin(qrCtx)
		if err != nil {
			return qrStartedMsg{gen: gen, err: localRemoteError(err)}
		}
		code, err := qrcode.New(qr.Content(), qrcode.Medium)
		if err != nil {
			return qrStartedMsg{gen: gen, err: err}
		}
		return qrStartedMsg{
			session: qr,
			ascii:   code.ToSmallString(false),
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
		styleDanger.Render("⚠ 删除本地账号"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleText.Render("即将删除账号：")+styleTextStrong.Render(truncateDisplay(targetName, innerW-14)),
		styleMuted.Render("此操作会清除该账号的本地会话及所有历史任务记录，且不可撤销。"),
		"",
		styleMuted.Render("请输入 DELETE 确认："),
		styleInputFocused.Width(innerW-2).Render(m.deleteInput.View()),
	)
	if m.deleteBusy {
		lines = append(lines, "", m.spinner.View()+" "+styleDanger.Render("正在删除…"))
	}
	if m.deleteError != "" {
		lines = append(lines, "", styleDanger.Render("✗ "+truncateDisplay(m.deleteError, innerW-2)))
	}
	return styleModalDanger.Width(boxW).Render(strings.Join(lines, "\n"))
}
