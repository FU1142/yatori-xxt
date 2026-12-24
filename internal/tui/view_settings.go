package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/yatori-dev/yatori-xxt/internal/config"
)

type settingsForm struct {
	fields   [5]textinput.Model
	protocol string
	field    int
}

func (m *appModel) openSettings() tea.Cmd {
	s := m.client.settings
	m.modal = modalSettings
	m.settingsForm = settingsForm{protocol: s.AIProtocol}
	for i, value := range []string{strconv.Itoa(s.WorkerCount), s.QuestionBankURL, s.AIBaseURL, s.AIKey, s.AIModel} {
		placeholder := "选填"
		if i == 0 {
			placeholder = ""
		}
		f := newInput(placeholder, 2048, 30, i == 3)
		f.SetValue(value)
		m.fields[i] = f
	}
	m.resizeSettings()
	return m.fields[0].Focus()
}

func (m *appModel) resizeSettings() {
	for i := range m.fields {
		resizeInput(&m.fields[i], min(68, m.width-6)-20)
	}
}

func (m *appModel) updateSettingsField(msg tea.Msg) tea.Cmd {
	if m.field == len(m.fields) {
		return nil
	}
	var cmd tea.Cmd
	m.fields[m.field], cmd = m.fields[m.field].Update(msg)
	return cmd
}

func (m *appModel) updateSettings(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "esc":
		m.modal = modalNone
		m.settingsForm = settingsForm{}
	case "enter":
		val := func(i int) string { return strings.TrimSpace(m.fields[i].Value()) }
		n, err := strconv.Atoi(val(0))
		if err != nil {
			m.notice = "并发数需为整数"
			return nil
		}
		settings := m.client.settings
		settings.AppConfig = config.AppConfig{WorkerCount: n, QuestionBankURL: val(1), AIBaseURL: val(2), AIKey: val(3), AIModel: val(4), AIProtocol: m.protocol}
		if err := m.client.saveSettings(settings); err != nil {
			m.notice = err.Error()
			return nil
		}
		m.modal = modalNone
		m.settingsForm = settingsForm{}
		m.notice = "已保存"
	case "tab", "down", "up", "shift+tab":
		if m.field < len(m.fields) {
			m.fields[m.field].Blur()
		}
		size := len(m.fields) + 1
		step := 1
		if key == "up" || key == "shift+tab" {
			step = size - 1
		}
		m.field = (m.field + step) % size
		if m.field < len(m.fields) {
			return m.fields[m.field].Focus()
		}
	default:
		if m.field == len(m.fields) && (key == "left" || key == "right" || key == " ") {
			if m.protocol == config.ChatCompletions {
				m.protocol = config.Responses
			} else {
				m.protocol = config.ChatCompletions
			}
			return nil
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
	for i, name := range []string{"并发数", "题库 URL", "AI 地址", "AI 密钥", "AI 模型", "AI 协议"} {
		focused := i == m.field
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
		} else {
			chatStyle, respStyle := styleTabInactive, styleTabInactive
			if m.protocol == config.Responses {
				respStyle = styleTabActive
			} else {
				chatStyle = styleTabActive
			}
			if inner-12 >= 32 {
				value = chatStyle.Render("Chat Completions") + " " + respStyle.Render("Responses")
			} else {
				name := "Chat Completions"
				if m.protocol == config.Responses {
					name = "Responses"
				}
				value = styleTabActiveCompact.Render(truncateDisplay(name, max(4, inner-12)))
			}
		}
		lines = append(lines, label+value)
	}
	return stylePanelFocused.Width(w - 2).Render(strings.Join(lines, "\n")), []string{
		keyHint("Enter", "保存"),
		keyHint("Esc", "取消"),
		keyHint("↑↓", "移动"),
		keyHint("←→", "协议"),
	}
}
