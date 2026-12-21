package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colorPrimary      = lipgloss.AdaptiveColor{Light: "#295B76", Dark: "#8ABACC"}
	colorBorder       = lipgloss.AdaptiveColor{Light: "#B6C0C9", Dark: "#495464"}
	styleText         = lipgloss.NewStyle()
	styleTextStrong   = styleText.Bold(true)
	styleMuted        = styleText.Foreground(lipgloss.AdaptiveColor{Light: "#576473", Dark: "#97A5B2"})
	styleAccent       = styleTextStrong.Foreground(colorPrimary)
	styleSuccess      = styleText.Foreground(lipgloss.AdaptiveColor{Light: "#287053", Dark: "#89B99D"})
	styleWarning      = styleText.Foreground(lipgloss.AdaptiveColor{Light: "#855717", Dark: "#D3B482"})
	styleDanger       = styleText.Foreground(lipgloss.AdaptiveColor{Light: "#AC4048", Dark: "#E19395"})
	styleHeaderRule   = styleText.Foreground(colorBorder)
	stylePanel        = styleText.Border(lipgloss.RoundedBorder()).BorderForeground(colorBorder).Padding(0, 1)
	stylePanelFocused = stylePanel.BorderForeground(colorPrimary)
)

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
}

func truncateDisplay(s string, maxWidth int) string {
	s = clean(s)
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth < 3 {
		return "."
	}
	return runewidth.Truncate(s, maxWidth, "...")
}

func padRight(s string, targetWidth int) string {
	w := lipgloss.Width(s)
	if w >= targetWidth {
		return s
	}
	return s + strings.Repeat(" ", targetWidth-w)
}

func renderProgressBar(done, total, width int) string {
	n := 0
	if total > 0 {
		n = min(width, max(0, width*done/total))
	}
	return styleAccent.Render(strings.Repeat("━", n)) + styleHeaderRule.Render(strings.Repeat("─", width-n))
}

func panel(lines []string, focused bool, w, h int) string {
	style := stylePanel
	if focused {
		style = stylePanelFocused
	}
	return style.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}

func choice(selected bool, title string, width int) string {
	title = truncateDisplay(title, width-2)
	if selected {
		return styleAccent.Render("› " + title)
	}
	return "  " + title
}

func windowStart(pos, length, count int) int {
	return max(0, min(pos-count/2, length-count))
}

func spread(left, right string, width int) string {
	return left + strings.Repeat(" ", max(1, width-lipgloss.Width(left)-lipgloss.Width(right))) + right
}

func formatPercent(done, total int) string {
	if total <= 0 {
		return "0%"
	}
	pct := (done * 100) / total
	if pct > 100 {
		pct = 100
	}
	return fmt.Sprintf("%d%%", pct)
}
