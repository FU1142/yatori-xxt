package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

var (
	logTimestampRe = regexp.MustCompile(`^(\[?\d{4}[-/]\d{2}[-/]\d{2}[ T]\d{2}:\d{2}:\d{2}(?:\.\d+)?\]?|\[\d{2}:\d{2}:\d{2}\]|\d{2}:\d{2}:\d{2})`)
	logBracketRe   = regexp.MustCompile(`\[[^\[\]]{1,24}\]`)
	logKVRe        = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z0-9_-]{1,20})=([^\s,;]+)`)
	logMetricRe    = regexp.MustCompile(`\b(\d+/\d+|\d+(?:\.\d+)?%)\b`)
)

func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(strings.Trim(key, `"'`)))
	switch {
	case strings.Contains(k, "secret"),
		strings.Contains(k, "password"),
		strings.Contains(k, "passwd"),
		strings.Contains(k, "api_key"),
		strings.Contains(k, "apikey"),
		strings.Contains(k, "token"),
		strings.Contains(k, "cookie"):
		return true
	default:
		return false
	}
}

func isNumericToken(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for i, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
			continue
		}
		if (r == '-' || r == '+') && i == 0 {
			continue
		}
		if r == '.' || r == '_' {
			continue
		}
		return false
	}
	return hasDigit
}

func highlightJSON(raw string, maxWidth int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return styleMuted.Render("暂无任务快照配置")
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		parsed = redactJSONValue(parsed)
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(parsed); err == nil {
			raw = strings.TrimRight(buf.String(), "\n")
		}
	}

	if maxWidth < 20 {
		maxWidth = 20
	}
	lines := strings.Split(raw, "\n")
	gutterW := len(fmt.Sprintf("%d", max(1, len(lines))))
	codeW := max(12, maxWidth-gutterW-3)

	out := make([]string, 0, len(lines))
	for i, l := range lines {
		lineNo := fmt.Sprintf("%*d", gutterW, i+1)
		gutter := synGutter.Render(lineNo + " | ")
		line := clean(l)
		if runewidth.StringWidth(line) > codeW {
			line = truncateDisplay(line, codeW)
		}
		out = append(out, gutter+highlightJSONLine(line))
	}
	return strings.Join(out, "\n")
}

func redactJSONValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, sub := range val {
			if isSensitiveKey(k) {
				if s, ok := sub.(string); ok && s != "" {
					res[k] = "********"
				} else {
					res[k] = ""
				}
				continue
			}
			res[k] = redactJSONValue(sub)
		}
		return res
	case []any:
		res := make([]any, len(val))
		for i, sub := range val {
			res[i] = redactJSONValue(sub)
		}
		return res
	default:
		return v
	}
}

func highlightJSONLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]

	if strings.HasPrefix(trimmed, `"`) {
		if colonIdx := strings.Index(trimmed, `":`); colonIdx > 0 {
			keyToken := trimmed[:colonIdx+1]
			rest := strings.TrimSpace(trimmed[colonIdx+2:])
			return indent + synKey.Render(keyToken) + synPunct.Render(": ") + highlightJSONValueToken(rest)
		}
	}
	return indent + highlightJSONValueToken(trimmed)
}

func highlightJSONValueToken(tok string) string {
	suffix := ""
	if strings.HasSuffix(tok, ",") {
		suffix = synPunct.Render(",")
		tok = strings.TrimSuffix(tok, ",")
	}
	switch {
	case tok == "{" || tok == "}" || tok == "[" || tok == "]" || tok == "{}" || tok == "[]":
		return synPunct.Render(tok) + suffix
	case tok == `"********"`:
		return synSecret.Render(tok) + suffix
	case strings.HasPrefix(tok, `"`) && strings.HasSuffix(tok, `"`):
		return synString.Render(tok) + suffix
	case tok == "true" || tok == "false" || tok == "null":
		return synBool.Render(tok) + suffix
	case isNumericToken(tok):
		return synNumber.Render(tok) + suffix
	default:
		return styleText.Render(tok) + suffix
	}
}

func highlightLogLines(lines []string, maxWidth int) string {
	if len(lines) == 0 {
		return ""
	}
	if maxWidth < 20 {
		maxWidth = 20
	}
	out := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(clean(raw))
		if line == "" {
			continue
		}
		wrapped := wrapDisplayText(line, maxWidth)
		for idx, seg := range wrapped {
			if idx == 0 {
				out = append(out, highlightLogLine(seg))
			} else {
				out = append(out, synGutter.Render("  -> ")+highlightLogSegment(seg, detectLogSeverity(line)))
			}
		}
	}
	return strings.Join(out, "\n")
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

func highlightLogLine(line string) string {
	sev := detectLogSeverity(line)
	var prefix strings.Builder

	if m := logTimestampRe.FindStringIndex(line); m != nil && m[0] == 0 {
		ts := line[m[0]:m[1]]
		prefix.WriteString(synTime.Render(ts))
		prefix.WriteString(" ")
		line = strings.TrimLeft(line[m[1]:], " ")
	}

	switch sev {
	case sevError:
		prefix.WriteString(styleDanger.Render("[ERR] "))
	case sevWarn:
		prefix.WriteString(styleWarning.Render("[WRN] "))
	case sevSuccess:
		prefix.WriteString(styleSuccess.Render("[OK] "))
	default:
		prefix.WriteString(styleAccent.Render("> "))
	}

	return prefix.String() + highlightLogSegment(line, sev)
}

func highlightLogSegment(seg string, sev logSeverity) string {
	baseStyle := styleText
	switch sev {
	case sevError:
		baseStyle = styleDanger
	case sevWarn:
		baseStyle = styleWarning
	case sevSuccess:
		baseStyle = styleSuccess
	}

	if sev == sevError {
		return baseStyle.Render(seg)
	}

	parts := strings.Split(seg, " ")
	for i, tok := range parts {
		if tok == "" {
			continue
		}
		switch {
		case logBracketRe.MatchString(tok) && strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]"):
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
				k := tok[:eq]
				v := tok[eq+1:]
				if isSensitiveKey(k) {
					v = "****"
				}
				parts[i] = synKey.Render(k) + synPunct.Render("=") + synNumber.Render(v)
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

func wrapDisplayText(s string, width int) []string {
	if width < 8 {
		width = 8
	}
	if runewidth.StringWidth(s) <= width {
		return []string{s}
	}
	var lines []string
	var cur strings.Builder
	curW := 0
	limit := width
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if rw == 0 && !unicode.IsPrint(r) {
			continue
		}
		if curW+rw > limit && curW > 0 {
			lines = append(lines, cur.String())
			cur.Reset()
			curW = 0
			limit = max(8, width-5)
		}
		cur.WriteRune(r)
		curW += rw
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return lines
}
