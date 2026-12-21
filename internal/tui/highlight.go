package tui

import (
	"regexp"
	"strings"
)

var (
	logSecret      = regexp.MustCompile(`(?i)(?:\b(?:[a-z0-9_-]*(?:secret|password|passwd|token|cookie|api[_-]?key|authorization)|enc)\b["']?\s*[:=]\s*|\bbearer\s+).*`)
	logTimestampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}(?:\.\d+)?`)
	logBracketRe   = regexp.MustCompile(`^\[[^\]]+\]$`)
	logKVRe        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*=\S+$`)
	logMetricRe    = regexp.MustCompile(`^\d+(?:/\d+|%)$`)
)

func safeLog(line string) string {
	return logSecret.ReplaceAllString(clean(line), "********")
}

type logSeverity int

const (
	sevInfo logSeverity = iota
	sevSuccess
	sevWarn
	sevError
)

func detectLogSeverity(line string) logSeverity {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(line, "失败") || strings.Contains(line, "错误") || strings.Contains(line, "异常") ||
		strings.Contains(lower, "error") || strings.Contains(lower, "fail") || strings.Contains(lower, "panic"):
		return sevError
	case strings.Contains(line, "警告") || strings.Contains(lower, "warn") || strings.Contains(line, "重试"):
		return sevWarn
	case strings.Contains(line, "完成") || strings.Contains(line, "成功") || strings.Contains(lower, "success") || strings.Contains(lower, "done"):
		return sevSuccess
	default:
		return sevInfo
	}
}

func highlightLogLines(lines []string, width int) string {
	out := make([]string, len(lines))
	for i, raw := range lines {
		line := strings.TrimSpace(safeLog(raw))
		if line == "" {
			out[i] = ""
			continue
		}
		out[i] = highlightLogLine(line, width)
	}
	return strings.Join(out, "\n")
}

func highlightLogLine(line string, width int) string {
	sev := detectLogSeverity(line)
	var prefix strings.Builder
	prefixW := 0

	if m := logTimestampRe.FindStringIndex(line); m != nil && m[0] == 0 {
		ts := line[m[0]:m[1]]
		if width-len(ts)-8 >= 12 {
			prefix.WriteString(synTime.Render(ts))
			prefix.WriteString(" ")
			prefixW += len(ts) + 1
		}
		line = strings.TrimLeft(line[m[1]:], " ")
	}

	switch sev {
	case sevError:
		prefix.WriteString(styleDanger.Render("[ERR] "))
		prefixW += 6
	case sevWarn:
		prefix.WriteString(styleWarning.Render("[WRN] "))
		prefixW += 6
	case sevSuccess:
		prefix.WriteString(styleSuccess.Render("[OK] "))
		prefixW += 5
	default:
		prefix.WriteString(styleAccent.Render("▸ "))
		prefixW += 2
	}

	rem := width - prefixW
	if rem < 4 {
		return truncateDisplay(line, max(1, width))
	}
	seg := truncateDisplay(line, rem)
	return prefix.String() + highlightLogSegment(seg, sev)
}

func highlightLogSegment(seg string, sev logSeverity) string {
	baseStyle := styleText
	switch sev {
	case sevError:
		return styleDanger.Render(seg)
	case sevWarn:
		baseStyle = styleWarning
	case sevSuccess:
		baseStyle = styleSuccess
	}

	parts := strings.Split(seg, " ")
	for i, tok := range parts {
		if tok == "" {
			continue
		}
		switch {
		case logBracketRe.MatchString(tok):
			upper := strings.ToUpper(tok)
			switch {
			case strings.Contains(upper, "ERR") || strings.Contains(upper, "FAIL"):
				parts[i] = styleDanger.Render(tok)
			case strings.Contains(upper, "WARN"):
				parts[i] = styleWarning.Render(tok)
			case strings.Contains(upper, "OK") || strings.Contains(upper, "DONE") || strings.Contains(upper, "SUCCESS"):
				parts[i] = styleSuccess.Render(tok)
			default:
				parts[i] = synTag.Render(tok)
			}
		case logKVRe.MatchString(tok):
			eq := strings.IndexByte(tok, '=')
			if eq > 0 {
				parts[i] = synKey.Render(tok[:eq]) + synPunct.Render("=") + synNumber.Render(tok[eq+1:])
			} else {
				parts[i] = baseStyle.Render(tok)
			}
		case logMetricRe.MatchString(tok):
			parts[i] = styleAccent.Render(tok)
		default:
			parts[i] = baseStyle.Render(tok)
		}
	}
	return strings.Join(parts, " ")
}
