package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colorPrimary   = lipgloss.AdaptiveColor{Light: "#4F46E5", Dark: "#89B4FA"}
	colorPrimaryBg = lipgloss.AdaptiveColor{Light: "#E0E7FF", Dark: "#263150"}
	colorAccent    = lipgloss.AdaptiveColor{Light: "#7C3AED", Dark: "#CBA6F7"}
	colorSecondary = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#74C7EC"}
	colorSuccess   = lipgloss.AdaptiveColor{Light: "#059669", Dark: "#A6E3A1"}
	colorSuccessBg = lipgloss.AdaptiveColor{Light: "#DCFCE7", Dark: "#173428"}
	colorWarning   = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FAB387"}
	colorWarningBg = lipgloss.AdaptiveColor{Light: "#FEF3C7", Dark: "#3B2817"}
	colorDanger    = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F38BA8"}
	colorDangerBg  = lipgloss.AdaptiveColor{Light: "#FEE2E2", Dark: "#3F1C27"}

	colorText       = lipgloss.AdaptiveColor{Light: "#1E293B", Dark: "#CDD6F4"}
	colorTextStrong = lipgloss.AdaptiveColor{Light: "#0F172A", Dark: "#F5F7FF"}
	colorMuted      = lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#9399B2"}
	colorSubtle     = lipgloss.AdaptiveColor{Light: "#94A3B8", Dark: "#6C7086"}
	colorBorder     = lipgloss.AdaptiveColor{Light: "#CBD5E1", Dark: "#454B66"}
	colorSurface    = lipgloss.AdaptiveColor{Light: "#F1F5F9", Dark: "#1E2030"}
	colorSurfaceHi  = lipgloss.AdaptiveColor{Light: "#E2E8F0", Dark: "#2B3048"}
	colorDarkText   = lipgloss.Color("#11111B")
)

var (
	styleBrandBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorDarkText).
			Background(colorPrimary).
			Padding(0, 1)

	styleAccountPillActive = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	styleAccountPillEmpty = lipgloss.NewStyle().
				Foreground(colorWarning).
				Background(colorWarningBg).
				Bold(true).
				Padding(0, 1)

	styleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorDarkText).
			Background(colorPrimary).
			Padding(0, 1)

	styleTabInactive = lipgloss.NewStyle().
				Foreground(colorMuted).
				Background(colorSurface).
				Padding(0, 1)

	styleTabActiveCompact = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorDarkText).
				Background(colorPrimary)

	styleTabInactiveCompact = lipgloss.NewStyle().
				Foreground(colorMuted)

	styleHeaderRule = lipgloss.NewStyle().Foreground(colorBorder)

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1)

	stylePanelFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	stylePanelDanger = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorDanger).
				Padding(0, 1)

	stylePanelTitle    = lipgloss.NewStyle().Bold(true).Foreground(colorPrimary)
	stylePanelTitleDim = lipgloss.NewStyle().Bold(true).Foreground(colorMuted)

	styleText       = lipgloss.NewStyle().Foreground(colorText)
	styleTextStrong = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	styleMuted      = lipgloss.NewStyle().Foreground(colorMuted)
	styleSubtle     = lipgloss.NewStyle().Foreground(colorSubtle)
	styleAccent     = lipgloss.NewStyle().Bold(true).Foreground(colorPrimary)
	styleSecondary  = lipgloss.NewStyle().Bold(true).Foreground(colorSecondary)
	styleViolet     = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
	styleSuccess    = lipgloss.NewStyle().Bold(true).Foreground(colorSuccess)
	styleWarning    = lipgloss.NewStyle().Bold(true).Foreground(colorWarning)
	styleDanger     = lipgloss.NewStyle().Bold(true).Foreground(colorDanger)

	styleInputFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	styleInputBlurred = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorBorder).
				Padding(0, 1)

	styleBadgeSuccess = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	styleBadgeInfo = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Background(colorSurfaceHi).
			Bold(true).
			Padding(0, 1)

	styleBadgeWarn = lipgloss.NewStyle().
			Foreground(colorWarning).
			Background(colorWarningBg).
			Bold(true).
			Padding(0, 1)

	styleBadgeDanger = lipgloss.NewStyle().
				Foreground(colorDanger).
				Background(colorDangerBg).
				Bold(true).
				Padding(0, 1)

	styleBadgePrimary = lipgloss.NewStyle().
				Foreground(colorDarkText).
				Background(colorPrimary).
				Bold(true).
				Padding(0, 1)

	styleBadgeMuted = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface).
			Padding(0, 1)

	styleKeyCap = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary).
			Background(colorPrimaryBg).
			Padding(0, 1)

	styleKeyDesc = lipgloss.NewStyle().Foreground(colorMuted)

	styleToastWarn = lipgloss.NewStyle().
			Foreground(colorWarning).
			Background(colorWarningBg).
			Bold(true).
			Padding(0, 1)

	styleToastSuccess = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	synKey    = lipgloss.NewStyle().Foreground(colorSecondary)
	synNumber = lipgloss.NewStyle().Foreground(colorWarning)
	synPunct  = lipgloss.NewStyle().Foreground(colorMuted)
	synTime   = lipgloss.NewStyle().Foreground(colorSubtle)
	synTag    = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
)

func applyInputStyle(in *textinput.Model, focused bool) {
	if focused {
		in.PromptStyle = lipgloss.NewStyle().Foreground(colorPrimary).Background(colorSurfaceHi).Bold(true)
		in.TextStyle = lipgloss.NewStyle().Foreground(colorTextStrong).Background(colorSurfaceHi).Bold(true)
		in.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorMuted).Background(colorSurfaceHi)
		in.Cursor.Style = lipgloss.NewStyle().Foreground(colorDarkText).Background(colorPrimary).Bold(true)
		in.Cursor.TextStyle = in.TextStyle
		return
	}
	in.PromptStyle = lipgloss.NewStyle().Foreground(colorBorder).Background(colorSurface)
	in.TextStyle = lipgloss.NewStyle().Foreground(colorText).Background(colorSurface)
	in.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorSubtle).Background(colorSurface)
	in.Cursor.Style = lipgloss.NewStyle().Foreground(colorMuted).Background(colorSurface)
	in.Cursor.TextStyle = in.TextStyle
}

func renderInputView(in textinput.Model, prompt string, focused bool, totalWidth int) string {
	in.Prompt = prompt
	applyInputStyle(&in, focused)
	promptW := lipgloss.Width(prompt)
	in.Width = max(4, totalWidth-promptW-1)
	in.SetCursor(in.Position())
	v := in.View()
	bg := colorSurface
	if focused {
		bg = colorSurfaceHi
	}
	if in.Value() == "" {
		v = strings.TrimRight(v, " ")
	}
	if gap := totalWidth - lipgloss.Width(v); gap > 0 {
		v += lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", gap))
	}
	return v
}

func renderLoading(sp spinner.Model, text string, maxWidth int) string {
	return sp.View() + " " + styleSecondary.Render(truncateDisplay(text, max(1, maxWidth-3)))
}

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
	if width <= 0 {
		return ""
	}
	filled := 0
	if total > 0 {
		filled = min(width, max(0, width*done/total))
	}
	startRGB := [3]int{0x7C, 0x3A, 0xED}
	endRGB := [3]int{0x74, 0xC7, 0xEC}
	if total > 0 && done >= total {
		startRGB = [3]int{0x34, 0xD3, 0x99}
		endRGB = [3]int{0xA6, 0xE3, 0xA1}
	}
	var b strings.Builder
	for i := 0; i < filled; i++ {
		t := 0.0
		if width > 1 {
			t = float64(i) / float64(width-1)
		}
		r := startRGB[0] + int(float64(endRGB[0]-startRGB[0])*t)
		g := startRGB[1] + int(float64(endRGB[1]-startRGB[1])*t)
		bl := startRGB[2] + int(float64(endRGB[2]-startRGB[2])*t)
		c := lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", r, g, bl))
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render("━"))
	}
	if filled < width {
		b.WriteString(styleHeaderRule.Render(strings.Repeat("─", width-filled)))
	}
	return b.String()
}

func panel(lines []string, focused bool, w, h int) string {
	style := stylePanel
	if focused {
		style = stylePanelFocused
	}
	return style.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}

func choice(selected bool, title string, width int) string {
	if width <= 2 {
		return truncateDisplay(title, width)
	}
	text := truncateDisplay(title, width-2)
	if selected {
		prefix := lipgloss.NewStyle().Foreground(colorPrimary).Background(colorPrimaryBg).Bold(true).Render("▸ ")
		body := lipgloss.NewStyle().Foreground(colorTextStrong).Background(colorPrimaryBg).Bold(true).Render(padRight(text, width-2))
		return prefix + body
	}
	return styleText.Render("  " + text)
}

type styledSpan struct {
	text  string
	fg    lipgloss.TerminalColor
	bold  bool
	plain bool
}

func renderRow(selected bool, left, right []styledSpan, width int) string {
	if width <= 2 {
		return ""
	}
	renderSpan := func(sp styledSpan) string {
		st := lipgloss.NewStyle()
		if !sp.plain && sp.fg != nil {
			st = st.Foreground(sp.fg)
		} else if selected {
			st = st.Foreground(colorTextStrong)
		} else {
			st = st.Foreground(colorText)
		}
		if sp.bold || (selected && sp.plain) {
			st = st.Bold(true)
		}
		if selected {
			st = st.Background(colorPrimaryBg)
		}
		return st.Render(sp.text)
	}
	var lb, rb strings.Builder
	if selected {
		lb.WriteString(lipgloss.NewStyle().Foreground(colorPrimary).Background(colorPrimaryBg).Bold(true).Render("▸ "))
	} else {
		lb.WriteString("  ")
	}
	for _, sp := range left {
		lb.WriteString(renderSpan(sp))
	}
	for _, sp := range right {
		rb.WriteString(renderSpan(sp))
	}
	lStr, rStr := lb.String(), rb.String()
	gap := max(0, width-lipgloss.Width(lStr)-lipgloss.Width(rStr))
	if selected {
		filler := lipgloss.NewStyle().Background(colorPrimaryBg).Render(strings.Repeat(" ", gap))
		return lStr + filler + rStr
	}
	return lStr + strings.Repeat(" ", gap) + rStr
}

func kindBadge(kind string) string {
	label := labels[kind]
	if label == "" {
		label = clean(kind)
	}
	switch kind {
	case "task_points":
		return styleBadgePrimary.Render(label)
	case "works":
		return styleBadgeInfo.Render(label)
	case "exams":
		return styleBadgeWarn.Render(label)
	default:
		return styleBadgeMuted.Render(label)
	}
}

func keyHint(key, desc string) string {
	return styleKeyCap.Render(key) + " " + styleKeyDesc.Render(desc)
}

func formatKeyBar(hints []string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	var out []string
	used := 0
	for _, h := range hints {
		w := lipgloss.Width(h)
		sep := 0
		if len(out) > 0 {
			sep = 2
		}
		if used+sep+w > maxWidth {
			if len(out) == 0 {
				return truncateDisplay(h, maxWidth)
			}
			break
		}
		out = append(out, h)
		used += sep + w
	}
	return strings.Join(out, "  ")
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
