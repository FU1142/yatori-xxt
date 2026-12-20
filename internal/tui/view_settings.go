package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/config"
)

const (
	settingRowWorkerCount = iota
	settingRowQBEndpoints
	settingRowQBAPIKey
	settingRowQBTimeout
	settingRowQBRetry
	settingRowAddAI
	settingFixedRows
)

func (m *appModel) settingRowCount() int {
	return settingFixedRows + len(m.client.configStore.Current().AI.Providers)
}

func (m *appModel) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	total := m.settingRowCount()
	if m.settingCursor >= total {
		m.settingCursor = max(0, total-1)
	}

	switch msg.String() {
	case "up", "k":
		if m.settingCursor > 0 {
			m.settingCursor--
		}
		return m, nil
	case "down", "j":
		if m.settingCursor < total-1 {
			m.settingCursor++
		}
		return m, nil
	case "left", "h":
		return m.adjustSettingDelta(-1)
	case "right", "l":
		return m.adjustSettingDelta(1)
	case " ":
		if m.settingCursor >= settingFixedRows {
			idx := m.settingCursor - settingFixedRows
			cfg := m.client.configStore.Current()
			if idx >= 0 && idx < len(cfg.AI.Providers) {
				cfg.AI.Providers[idx].Enabled = !cfg.AI.Providers[idx].Enabled
				if err := m.client.saveSQLiteSettings(cfg); err != nil {
					return m, m.setToast(toastError, "保存设置失败 "+err.Error())
				}
				return m, m.setToast(toastSuccess, "已更新 AI 状态")
			}
		}
		return m, nil
	case "d", "delete":
		if m.settingCursor >= settingFixedRows {
			idx := m.settingCursor - settingFixedRows
			cfg := m.client.configStore.Current()
			if idx >= 0 && idx < len(cfg.AI.Providers) {
				cfg.AI.Providers = append(cfg.AI.Providers[:idx], cfg.AI.Providers[idx+1:]...)
				if err := m.client.saveSQLiteSettings(cfg); err != nil {
					return m, m.setToast(toastError, "删除 AI 失败 "+err.Error())
				}
				if m.settingCursor >= m.settingRowCount() {
					m.settingCursor = max(0, m.settingRowCount()-1)
				}
				return m, m.setToast(toastSuccess, "已删除 AI 提供方")
			}
		}
		return m, nil
	case "enter":
		return m.openSettingEditor()
	}
	return m, nil
}

func (m *appModel) adjustSettingDelta(delta int) (tea.Model, tea.Cmd) {
	cfg := m.client.configStore.Current()
	switch m.settingCursor {
	case settingRowWorkerCount:
		next := cfg.Task.EffectiveWorkerCount() + delta
		if next < 1 {
			next = 1
		}
		if next > 32 {
			next = 32
		}
		cfg.Task.WorkerCount = next
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			return m, m.setToast(toastError, "保存失败 "+err.Error())
		}
		return m, m.setToast(toastSuccess, fmt.Sprintf("并发数已保存为 %d", next))
	case settingRowQBTimeout:
		next := cfg.QuestionBank.TimeoutSeconds + delta*5
		if next < 5 {
			next = 5
		}
		if next > 120 {
			next = 120
		}
		cfg.QuestionBank.TimeoutSeconds = next
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			return m, m.setToast(toastError, "保存失败 "+err.Error())
		}
		return m, m.setToast(toastSuccess, fmt.Sprintf("题库超时已保存为 %d 秒", next))
	case settingRowQBRetry:
		next := cfg.QuestionBank.EffectiveRetryCount() + delta
		if next < 0 {
			next = 0
		}
		if next > 5 {
			next = 5
		}
		cfg.QuestionBank.RetryCount = &next
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			return m, m.setToast(toastError, "保存失败 "+err.Error())
		}
		return m, m.setToast(toastSuccess, fmt.Sprintf("题库重试已保存为 %d 次", next))
	default:
		if delta < 0 {
			return m, m.switchTab(tabTasks)
		}
		return m, m.switchTab(tabAccounts)
	}
}

func (m *appModel) openSettingEditor() (tea.Model, tea.Cmd) {
	cfg := m.client.configStore.Current()
	switch m.settingCursor {
	case settingRowQBEndpoints:
		m.modal = modalEditSetting
		m.settingEditField = settingRowQBEndpoints
		m.settingEditTitle = "编辑题库接口地址"
		m.settingEditHint = "多个接口用英文逗号分隔，留空则清空"
		m.settingEditErr = ""
		m.settingEditIn.EchoMode = textinput.EchoNormal
		m.settingEditIn.SetValue(strings.Join(cfg.QuestionBank.Endpoints, ", "))
		m.settingEditIn.Focus()
		return m, textinput.Blink
	case settingRowQBAPIKey:
		m.modal = modalEditSetting
		m.settingEditField = settingRowQBAPIKey
		m.settingEditTitle = "编辑题库 API Key"
		m.settingEditHint = "保存至本地 SQLite 数据库"
		m.settingEditErr = ""
		m.settingEditIn.EchoMode = textinput.EchoPassword
		m.settingEditIn.EchoCharacter = '*'
		m.settingEditIn.SetValue(cfg.QuestionBank.APIKey)
		m.settingEditIn.Focus()
		return m, textinput.Blink
	case settingRowAddAI:
		return m.openAIModal(-1)
	default:
		if m.settingCursor >= settingFixedRows {
			return m.openAIModal(m.settingCursor - settingFixedRows)
		}
		return m, nil
	}
}

func (m *appModel) updateEditSettingModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		m.settingEditIn.Blur()
		return m, nil
	case "enter":
		cfg := m.client.configStore.Current()
		val := strings.TrimSpace(m.settingEditIn.Value())
		switch m.settingEditField {
		case settingRowQBEndpoints:
			var eps []string
			for _, part := range strings.Split(val, ",") {
				p := strings.TrimSpace(part)
				if p != "" {
					eps = append(eps, p)
				}
			}
			cfg.QuestionBank.Endpoints = eps
		case settingRowQBAPIKey:
			cfg.QuestionBank.APIKey = val
		}
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			m.settingEditErr = clean(err.Error())
			return m, nil
		}
		m.modal = modalNone
		m.settingEditIn.Blur()
		return m, m.setToast(toastSuccess, "设置已保存至 SQLite")
	}
	var cmd tea.Cmd
	m.settingEditIn, cmd = m.settingEditIn.Update(msg)
	return m, cmd
}

func (m *appModel) renderEditSettingModal() string {
	boxW := min(max(48, m.width-16), 64)
	innerW := boxW - 6
	var lines []string
	lines = append(lines,
		stylePanelTitle.Render(m.settingEditTitle),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleMuted.Render(m.settingEditHint),
		styleInputFocused.Width(innerW-2).Render(m.settingEditIn.View()),
	)
	if m.settingEditErr != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.settingEditErr, innerW-2)))
	}
	return styleModalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m *appModel) openAIModal(idx int) (tea.Model, tea.Cmd) {
	m.modal = modalEditAI
	m.aiEditIndex = idx
	m.aiFocus = 0
	m.aiEditErr = ""
	m.aiNameIn.SetValue("")
	m.aiBaseURLIn.SetValue("")
	m.aiAPIKeyIn.SetValue("")
	m.aiModelIn.SetValue("")
	if idx >= 0 {
		cfg := m.client.configStore.Current()
		if idx < len(cfg.AI.Providers) {
			p := cfg.AI.Providers[idx]
			m.aiNameIn.SetValue(p.Name)
			m.aiBaseURLIn.SetValue(p.BaseURL)
			m.aiAPIKeyIn.SetValue(p.APIKey)
			m.aiModelIn.SetValue(p.Model)
		}
	}
	m.focusAIInput(0)
	return m, textinput.Blink
}

func (m *appModel) focusAIInput(idx int) {
	m.aiFocus = idx
	m.aiNameIn.Blur()
	m.aiBaseURLIn.Blur()
	m.aiAPIKeyIn.Blur()
	m.aiModelIn.Blur()
	switch idx {
	case 0:
		m.aiNameIn.Focus()
	case 1:
		m.aiBaseURLIn.Focus()
	case 2:
		m.aiAPIKeyIn.Focus()
	case 3:
		m.aiModelIn.Focus()
	}
}

func (m *appModel) updateEditAIModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		m.focusAIInput(-1)
		return m, nil
	case "down", "tab":
		m.focusAIInput((m.aiFocus + 1) % 4)
		return m, textinput.Blink
	case "up", "shift+tab":
		m.focusAIInput((m.aiFocus + 3) % 4)
		return m, textinput.Blink
	case "enter":
		if m.aiFocus < 3 {
			m.focusAIInput(m.aiFocus + 1)
			return m, textinput.Blink
		}
		name := strings.TrimSpace(m.aiNameIn.Value())
		baseURL := strings.TrimSpace(m.aiBaseURLIn.Value())
		apiKey := strings.TrimSpace(m.aiAPIKeyIn.Value())
		modelName := strings.TrimSpace(m.aiModelIn.Value())
		if name == "" || baseURL == "" || modelName == "" {
			m.aiEditErr = "名称、接口地址和模型不能为空"
			return m, nil
		}
		cfg := m.client.configStore.Current()
		retry := 2
		item := config.AIProviderConfig{
			Enabled:        true,
			Name:           name,
			BaseURL:        baseURL,
			APIKey:         apiKey,
			Model:          modelName,
			TimeoutSeconds: 30,
			RetryCount:     &retry,
		}
		if m.aiEditIndex >= 0 && m.aiEditIndex < len(cfg.AI.Providers) {
			item.Enabled = cfg.AI.Providers[m.aiEditIndex].Enabled
			cfg.AI.Providers[m.aiEditIndex] = item
		} else {
			cfg.AI.Providers = append(cfg.AI.Providers, item)
		}
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			m.aiEditErr = clean(err.Error())
			return m, nil
		}
		m.modal = modalNone
		m.focusAIInput(-1)
		return m, m.setToast(toastSuccess, "AI 提供方已保存至 SQLite")
	}

	var cmd tea.Cmd
	switch m.aiFocus {
	case 0:
		m.aiNameIn, cmd = m.aiNameIn.Update(msg)
	case 1:
		m.aiBaseURLIn, cmd = m.aiBaseURLIn.Update(msg)
	case 2:
		m.aiAPIKeyIn, cmd = m.aiAPIKeyIn.Update(msg)
	case 3:
		m.aiModelIn, cmd = m.aiModelIn.Update(msg)
	}
	return m, cmd
}

func (m *appModel) renderEditAIModal() string {
	boxW := min(max(50, m.width-16), 64)
	innerW := boxW - 6
	title := "新增 AI 提供方"
	if m.aiEditIndex >= 0 {
		title = "编辑 AI 提供方"
	}
	fields := []struct {
		label string
		view  string
	}{
		{"名称", m.aiNameIn.View()},
		{"接口地址", m.aiBaseURLIn.View()},
		{"API Key", m.aiAPIKeyIn.View()},
		{"模型名称", m.aiModelIn.View()},
	}
	var lines []string
	lines = append(lines,
		stylePanelTitle.Render(title),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
	)
	for i, f := range fields {
		box := styleInputBlurred
		if i == m.aiFocus {
			box = styleInputFocused
		}
		lines = append(lines,
			styleMuted.Render(f.label),
			box.Width(innerW-2).Render(f.view),
		)
	}
	if m.aiEditErr != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.aiEditErr, innerW-2)))
	}
	return styleModalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m *appModel) renderSettingsView() string {
	h := m.contentHeight()
	cfg := m.client.configStore.Current()
	innerW := max(24, m.width-4)

	qbConfigured := len(cfg.QuestionBank.Endpoints) > 0 && strings.TrimSpace(cfg.QuestionBank.APIKey) != ""
	qbBadge := styleBadgeWarn.Render("题库未配置")
	if qbConfigured {
		qbBadge = styleBadgeSuccess.Render("题库已配置")
	}

	title := stylePanelTitle.Render("本地设置 (SQLite)")
	gap := max(1, innerW-lipgloss.Width(title)-lipgloss.Width(qbBadge))
	header := title + strings.Repeat(" ", gap) + qbBadge

	epVal := "未设置"
	if len(cfg.QuestionBank.Endpoints) > 0 {
		epVal = fmt.Sprintf("%d 个接口 (%s)", len(cfg.QuestionBank.Endpoints), truncateDisplay(cfg.QuestionBank.Endpoints[0], max(12, innerW-36)))
	}
	keyVal := "未设置"
	if strings.TrimSpace(cfg.QuestionBank.APIKey) != "" {
		keyVal = "已配置 (********)"
	}

	type settingItem struct {
		label string
		value string
	}
	items := []settingItem{
		{"任务并发数", fmt.Sprintf("%d", cfg.Task.EffectiveWorkerCount())},
		{"题库接口地址", epVal},
		{"题库 API Key", keyVal},
		{"题库超时秒数", fmt.Sprintf("%d 秒", cfg.QuestionBank.TimeoutSeconds)},
		{"题库重试次数", fmt.Sprintf("%d 次", cfg.QuestionBank.EffectiveRetryCount())},
		{"新增 AI 提供方", "按 Enter 添加"},
	}

	var lines []string
	lines = append(lines, header, styleHeaderRule.Render(strings.Repeat("─", innerW)))

	for i, it := range items {
		selected := i == m.settingCursor
		labelStyled := styleTextStrong.Render(padRight(it.label, 18))
		if selected {
			labelStyled = styleAccent.Render(padRight(it.label, 18))
		}
		row := labelStyled + "  " + styleText.Render(truncateDisplay(it.value, max(10, innerW-24)))
		lines = append(lines, renderRow(selected, true, innerW, row))
	}

	if len(cfg.AI.Providers) > 0 {
		lines = append(lines, "", styleSectionTitle.Render(fmt.Sprintf("已配置 AI 提供方 (%d)", len(cfg.AI.Providers))))
		for i, p := range cfg.AI.Providers {
			rowIdx := settingFixedRows + i
			selected := rowIdx == m.settingCursor
			badge := styleBadgeMuted.Render("停用")
			if p.Enabled {
				badge = styleBadgeSuccess.Render("启用")
			}
			name := clean(p.Name)
			if name == "" {
				name = "未命名"
			}
			modelName := clean(p.Model)
			if modelName == "" {
				modelName = "-"
			}
			nameStyled := styleTextStrong.Render(truncateDisplay(name, 16))
			if selected {
				nameStyled = styleAccent.Render(truncateDisplay(name, 16))
			}
			row := badge + "  " + nameStyled + "  " + styleMuted.Render(truncateDisplay(modelName, max(10, innerW-32)))
			lines = append(lines, renderRow(selected, true, innerW, row))
		}
	}

	return stylePanelFocused.Width(m.width - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}
