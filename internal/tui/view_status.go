package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func (m *appModel) updateStatus(_ tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (m *appModel) renderStatusView() string {
	h := m.contentHeight()
	cfg := m.client.configStore.Current()

	qbConfigured := len(cfg.QuestionBank.Endpoints) > 0 && strings.TrimSpace(cfg.QuestionBank.APIKey) != ""
	qbBadge := styleBadgeWarn.Render("○ 题库未配置")
	if qbConfigured {
		qbBadge = styleBadgeSuccess.Render("● 题库已配置")
	}

	enabledAI := 0
	for _, p := range cfg.AI.Providers {
		if p.Enabled {
			enabledAI++
		}
	}

	if m.isWide() {
		leftW := (m.width * 50) / 100
		rightW := m.width - leftW - 1
		left := m.renderQBAndAICard(leftW, h, qbBadge, enabledAI)
		right := m.renderSystemCard(rightW, h)
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}

	return m.renderQBAndAICard(m.width, h, qbBadge, enabledAI)
}

func (m *appModel) renderQBAndAICard(w, h int, qbBadge string, enabledAI int) string {
	cfg := m.client.configStore.Current()
	innerW := max(24, w-4)

	var lines []string
	lines = append(lines,
		stylePanelTitle.Render("题库与 AI 配置"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleSectionTitle.Render("外部题库"),
		"  状态    "+qbBadge,
		fmt.Sprintf("  接口    %s", styleTextStrong.Render(fmt.Sprintf("%d 个", len(cfg.QuestionBank.Endpoints)))),
		fmt.Sprintf("  超时    %s", styleTextStrong.Render(fmt.Sprintf("%d 秒", cfg.QuestionBank.TimeoutSeconds))),
		fmt.Sprintf("  重试    %s", styleTextStrong.Render(fmt.Sprintf("%d 次", cfg.QuestionBank.EffectiveRetryCount()))),
		"",
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		styleSectionTitle.Render(fmt.Sprintf("AI 提供方（已启用 %d / %d）", enabledAI, len(cfg.AI.Providers))),
		"",
	)

	if len(cfg.AI.Providers) == 0 {
		lines = append(lines, "  "+styleMuted.Render("未配置 AI 提供方（可在 config.toml 中添加）"))
	} else {
		for _, p := range cfg.AI.Providers {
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
			row := fmt.Sprintf("  %s  %s  %s",
				badge,
				styleTextStrong.Render(truncateDisplay(name, 14)),
				styleMuted.Render(truncateDisplay(modelName, max(8, innerW-28))),
			)
			lines = append(lines, row)
		}
	}

	return stylePanelFocused.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}

func (m *appModel) renderSystemCard(w, h int) string {
	cfg := m.client.configStore.Current()
	innerW := max(24, w-4)

	version := clean(cfg.App.Version)
	if version == "" {
		version = "local"
	}

	var lines []string
	lines = append(lines,
		stylePanelTitle.Render("系统与运行状态"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleSectionTitle.Render("本地环境"),
		"  客户端版本    "+styleText.Render(truncateDisplay(version, innerW-16)),
		"  默认并发      "+styleTextStrong.Render(fmt.Sprintf("%d workers", cfg.Task.EffectiveWorkerCount())),
		"  数据库路径    "+styleMuted.Render(truncateDisplay(cfg.Database.Path, innerW-16)),
		"  任务日志目录  "+styleMuted.Render(truncateDisplay(cfg.Log.TaskDir, innerW-16)),
		"",
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		styleMuted.Render("提示：配置文件修改后会自动热重载，无需重启客户端。"),
	)

	return stylePanel.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}
