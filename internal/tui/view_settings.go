package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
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
	case "left", "h":
		return m.adjustSettingDelta(-1)
	case "right", "l":
		return m.adjustSettingDelta(1)
	case " ", "d", "delete":
		idx := m.settingCursor - settingFixedRows
		if idx < 0 {
			return m, nil
		}
		cfg := m.client.configStore.Current()
		if idx >= len(cfg.AI.Providers) {
			return m, nil
		}
		if msg.String() == " " {
			cfg.AI.Providers[idx].Enabled = !cfg.AI.Providers[idx].Enabled
			if err := m.client.saveSQLiteSettings(cfg); err != nil {
				return m, m.setToast(toastError, "保存设置失败 "+err.Error())
			}
			return m, m.setToast(toastSuccess, "已更新 AI 状态")
		}
		cfg.AI.Providers = append(cfg.AI.Providers[:idx], cfg.AI.Providers[idx+1:]...)
		if err := m.client.saveSQLiteSettings(cfg); err != nil {
			return m, m.setToast(toastError, "删除 AI 失败 "+err.Error())
		}
		m.settingCursor = min(m.settingCursor, m.settingRowCount()-1)
		return m, m.setToast(toastSuccess, "已删除 AI 提供方")
	case "enter":
		return m.openSettingEditor()
	}
	return m, nil
}

func (m *appModel) adjustSettingDelta(delta int) (tea.Model, tea.Cmd) {
	cfg := m.client.configStore.Current()
	var saved string
	switch m.settingCursor {
	case settingRowWorkerCount:
		cfg.Task.WorkerCount = min(32, max(1, cfg.Task.EffectiveWorkerCount()+delta))
		saved = fmt.Sprintf("并发数已保存为 %d", cfg.Task.WorkerCount)
	case settingRowQBTimeout:
		cfg.QuestionBank.TimeoutSeconds = min(120, max(5, cfg.QuestionBank.TimeoutSeconds+delta*5))
		saved = fmt.Sprintf("题库超时已保存为 %d 秒", cfg.QuestionBank.TimeoutSeconds)
	case settingRowQBRetry:
		next := min(5, max(0, cfg.QuestionBank.EffectiveRetryCount()+delta))
		cfg.QuestionBank.RetryCount = &next
		saved = fmt.Sprintf("题库重试已保存为 %d 次", next)
	default:
		if delta < 0 {
			return m, m.switchTab(tabTasks)
		}
		return m, m.switchTab(tabAccounts)
	}
	if err := m.client.saveSQLiteSettings(cfg); err != nil {
		return m, m.setToast(toastError, "保存失败 "+err.Error())
	}
	return m, m.setToast(toastSuccess, saved)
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
		styleAccent.Render(m.settingEditTitle),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleMuted.Render(m.settingEditHint),
		stylePanelFocused.Width(innerW-2).Render(m.settingEditIn.View()),
	)
	if m.settingEditErr != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.settingEditErr, innerW-2)))
	}
	return styleModalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m *appModel) openAIModal(idx int) (tea.Model, tea.Cmd) {
	m.modal = modalEditAI
	m.aiEditIndex = idx
	m.aiEditErr = ""
	var provider config.AIProviderConfig
	if idx >= 0 {
		cfg := m.client.configStore.Current()
		if idx < len(cfg.AI.Providers) {
			provider = cfg.AI.Providers[idx]
		}
	}
	m.aiNameIn.SetValue(provider.Name)
	m.aiBaseURLIn.SetValue(provider.BaseURL)
	m.aiAPIKeyIn.SetValue(provider.APIKey)
	m.aiModelIn.SetValue(provider.Model)
	m.focusAIInput(0)
	return m, textinput.Blink
}

func (m *appModel) aiInputs() [4]*textinput.Model {
	return [4]*textinput.Model{&m.aiNameIn, &m.aiBaseURLIn, &m.aiAPIKeyIn, &m.aiModelIn}
}

func (m *appModel) focusAIInput(idx int) {
	m.aiFocus = idx
	for i, input := range m.aiInputs() {
		if i == idx {
			input.Focus()
		} else {
			input.Blur()
		}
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
	field := m.aiInputs()[m.aiFocus]
	*field, cmd = field.Update(msg)
	return m, cmd
}

func (m *appModel) renderEditAIModal() string {
	boxW := min(max(50, m.width-16), 64)
	innerW := boxW - 6
	title := "新增 AI 提供方"
	if m.aiEditIndex >= 0 {
		title = "编辑 AI 提供方"
	}
	labels := [4]string{"名称", "接口地址", "API Key", "模型名称"}
	var lines []string
	lines = append(lines,
		styleAccent.Render(title),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
	)
	for i, field := range m.aiInputs() {
		lines = append(lines, styleMuted.Render(labels[i]), renderInput(field.View(), innerW-2, i == m.aiFocus))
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

	title := styleAccent.Render("本地设置 (SQLite)")
	header := spread(title, qbBadge, innerW)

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
		labelStyled := rowTitle(padRight(it.label, 18), selected)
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
			nameStyled := rowTitle(truncateDisplay(name, 16), selected)
			row := badge + "  " + nameStyled + "  " + styleMuted.Render(truncateDisplay(modelName, max(10, innerW-32)))
			lines = append(lines, renderRow(selected, true, innerW, row))
		}
	}

	return stylePanelFocused.Width(m.width - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}
