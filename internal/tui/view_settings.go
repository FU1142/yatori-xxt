package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/config"
)

const (
	workerField = iota
	bankField
	addressField
	keyField
	modelField
	modeField
	protocolField
)

var answerModes = []string{config.AnswerBuiltin, config.AnswerCustom, config.AnswerBank}

type settingsForm struct {
	answerMode string
	fields     [modeField]textinput.Model
	protocol   string
	field      int
}

func (s *settingsForm) settingsRows() []int {
	rows := []int{workerField, modeField}
	switch s.answerMode {
	case config.AnswerCustom:
		return append(rows, addressField, keyField, modelField, protocolField)
	case config.AnswerBank:
		return append(rows, bankField)
	}
	return rows
}

func (m *appModel) openSettings() tea.Cmd {
	s := m.client.settings
	m.modal = modalSettings
	m.settingsForm = settingsForm{answerMode: s.AnswerMode, protocol: s.AIProtocol}
	for i, value := range []string{strconv.Itoa(s.WorkerCount), s.QuestionBankURL, s.AIBaseURL, s.AIKey, s.AIModel} {
		placeholder := "必填"
		if i == keyField {
			placeholder = "选填"
		} else if i == workerField {
			placeholder = ""
		}
		f := newInput(placeholder, 2048, 30, i == keyField)
		f.SetValue(value)
		m.fields[i] = f
	}
	m.resizeSettings()
	return m.fields[workerField].Focus()
}

func (m *appModel) resizeSettings() {
	for i := range m.fields {
		resizeInput(&m.fields[i], min(68, m.width-6)-20)
	}
}

func (m *appModel) updateSettingsField(msg tea.Msg) tea.Cmd {
	field := m.settingsRows()[m.field]
	if field >= len(m.fields) {
		return nil
	}
	var cmd tea.Cmd
	m.fields[field], cmd = m.fields[field].Update(msg)
	return cmd
}

func (m *appModel) updateSettings(msg tea.KeyMsg) tea.Cmd {
	rows := m.settingsRows()
	field := rows[m.field]
	key := msg.String()
	switch key {
	case "esc":
		m.modal = modalNone
		m.settingsForm = settingsForm{}
	case "enter":
		val := func(i int) string { return strings.TrimSpace(m.fields[i].Value()) }
		n, err := strconv.Atoi(val(workerField))
		if err != nil {
			m.notice = "并发数需为整数"
			return nil
		}
		settings := m.client.settings
		settings.WorkerCount = n
		settings.AnswerMode = m.answerMode
		switch m.answerMode {
		case config.AnswerCustom:
			settings.AIBaseURL = val(addressField)
			settings.AIKey = val(keyField)
			settings.AIModel = val(modelField)
			settings.AIProtocol = m.protocol
		case config.AnswerBank:
			settings.QuestionBankURL = val(bankField)
		}
		if err := m.client.saveSettings(settings); err != nil {
			m.notice = err.Error()
			return nil
		}
		m.modal = modalNone
		m.settingsForm = settingsForm{}
		m.notice = "已保存"
	case "tab", "down", "up", "shift+tab":
		if field < len(m.fields) {
			m.fields[field].Blur()
		}
		size := len(rows)
		step := 1
		if key == "up" || key == "shift+tab" {
			step = size - 1
		}
		m.field = (m.field + step) % size
		field = rows[m.field]
		if field < len(m.fields) {
			return m.fields[field].Focus()
		}
	default:
		if key == "left" || key == "right" || key == " " {
			switch field {
			case modeField:
				step := 1
				if key == "left" {
					step = len(answerModes) - 1
				}
				m.answerMode = answerModes[(slices.Index(answerModes, m.answerMode)+step)%len(answerModes)]
				return nil
			case protocolField:
				if m.protocol == config.ChatCompletions {
					m.protocol = config.Responses
				} else {
					m.protocol = config.ChatCompletions
				}
				return nil
			}
		}
		return m.updateSettingsField(msg)
	}
	return nil
}

func (m *appModel) settingsView() (string, []string) {
	w := min(68, m.width-6)
	inner := w - 4
	var lines []string
	if m.contentHeight() >= 11 {
		lines = append(lines, stylePanelTitle.Render("设置"), styleHeaderRule.Render(strings.Repeat("─", inner)))
	}
	names := [...]string{"并发数", "题库 URL", "AI 地址", "AI 密钥", "AI 模型", "题目作答", "AI 协议"}
	for row, i := range m.settingsRows() {
		name := names[i]
		focused := row == m.field
		var label string
		if focused {
			label = styleAccent.Render("  " + padRight(name, 10))
		} else {
			label = styleMuted.Render("  " + padRight(name, 10))
		}
		var value string
		if i < len(m.fields) {
			prompt := "│ "
			if focused {
				prompt = "▎ "
			}
			value = renderInputView(m.fields[i], prompt, focused, max(8, inner-12))
		} else if i == modeField {
			value = settingTabs(inner-12, slices.Index(answerModes, m.answerMode), "学习通内置AI", "自定义AI", "题库")
		} else {
			selected := 0
			if m.protocol == config.Responses {
				selected = 1
			}
			value = settingTabs(inner-12, selected, "Chat Completions", "Responses")
		}
		lines = append(lines, label+value)
	}
	return stylePanelFocused.Width(w - 2).Render(strings.Join(lines, "\n")), []string{
		keyHint("Enter", "保存"),
		keyHint("Esc", "取消"),
		keyHint("↑↓", "移动"),
		keyHint("←→", "切换"),
	}
}

func settingTabs(width, selected int, names ...string) string {
	tabs := make([]string, len(names))
	for i, name := range names {
		style := styleTabInactive
		if i == selected {
			style = styleTabActive
		}
		tabs[i] = style.Render(name)
	}
	line := strings.Join(tabs, " ")
	if lipgloss.Width(line) <= width {
		return line
	}
	return styleTabActiveCompact.Render(truncateDisplay(names[selected], max(4, width)))
}
