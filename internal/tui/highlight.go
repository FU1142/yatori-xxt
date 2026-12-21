package tui

import (
	"regexp"
	"strings"
)

var logSecret = regexp.MustCompile(`(?i)(?:\b(?:[a-z0-9_-]*(?:secret|password|passwd|token|cookie|api[_-]?key|authorization)|enc)\b["']?\s*[:=]\s*|\bbearer\s+).*`)

func safeLog(line string) string {
	return logSecret.ReplaceAllString(clean(line), "********")
}

func highlightLogLines(lines []string, width int) string {
	out := make([]string, len(lines))
	for i, text := range lines {
		line := truncateDisplay(safeLog(text), width)
		switch {
		case strings.Contains(line, "失败") || strings.Contains(line, "错误"):
			line = styleDanger.Render(line)
		case strings.Contains(line, "完成"):
			line = styleSuccess.Render(line)
		case strings.Contains(line, "重试"):
			line = styleWarning.Render(line)
		}
		out[i] = line
	}
	return strings.Join(out, "\n")
}
