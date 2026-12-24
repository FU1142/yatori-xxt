package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colorPrimary   = lipgloss.Color("#89B4FA")
	colorPrimaryBg = lipgloss.Color("#263150")
	colorAccent    = lipgloss.Color("#CBA6F7")
	colorSecondary = lipgloss.Color("#74C7EC")
	colorSuccess   = lipgloss.Color("#A6E3A1")
	colorSuccessBg = lipgloss.Color("#173428")
	colorWarning   = lipgloss.Color("#FAB387")
	colorWarningBg = lipgloss.Color("#3B2817")
	colorDanger    = lipgloss.Color("#F38BA8")
	colorDangerBg  = lipgloss.Color("#3F1C27")

	colorText       = lipgloss.Color("#CDD6F4")
	colorTextStrong = lipgloss.Color("#F5F7FF")
	colorMuted      = lipgloss.Color("#9399B2")
	colorSubtle     = lipgloss.Color("#6C7086")
	colorBorder     = lipgloss.Color("#454B66")
	colorSurface    = lipgloss.Color("#1E2030")
	colorSurfaceHi  = lipgloss.Color("#2B3048")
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
		in.Cursor.TextStyle = in.TextStyle
		return
	}
	in.PromptStyle = lipgloss.NewStyle().Foreground(colorBorder).Background(colorSurface)
	in.TextStyle = lipgloss.NewStyle().Foreground(colorText).Background(colorSurface)
	in.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorSubtle).Background(colorSurface)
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
	percent := 0.0
	if total > 0 {
		percent = min(1, max(0, float64(done)/float64(total)))
	}
	start, end := "#7C3AED", string(colorSecondary)
	if percent == 1 {
		start, end = "#34D399", string(colorSuccess)
	}
	bar := progress.New(progress.WithWidth(width), progress.WithoutPercentage(),
		progress.WithFillCharacters('▰', '▱'), progress.WithScaledGradient(start, end),
		progress.WithColorProfile(lipgloss.ColorProfile()))
	bar.EmptyColor = string(colorBorder)
	return bar.ViewAs(percent)
}

func panel(lines []string, focused bool, w, h int) string {
	style := stylePanel
	if focused {
		style = stylePanelFocused
	}
	return style.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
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
