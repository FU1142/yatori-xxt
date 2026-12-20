package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colorPrimary   = lipgloss.AdaptiveColor{Light: "#4F46E5", Dark: "#89B4FA"}
	colorPrimaryBg = lipgloss.AdaptiveColor{Light: "#E8E5FF", Dark: "#262D47"}
	colorAccent    = lipgloss.AdaptiveColor{Light: "#7C3AED", Dark: "#CBA6F7"}
	colorSecondary = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#74C7EC"}
	colorSuccess   = lipgloss.AdaptiveColor{Light: "#059669", Dark: "#A6E3A1"}
	colorSuccessBg = lipgloss.AdaptiveColor{Light: "#DCFCE7", Dark: "#163026"}
	colorWarning   = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FAB387"}
	colorWarningBg = lipgloss.AdaptiveColor{Light: "#FEF3C7", Dark: "#362617"}
	colorDanger    = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F38BA8"}
	colorDangerBg  = lipgloss.AdaptiveColor{Light: "#FEE2E2", Dark: "#3B1B24"}

	colorText       = lipgloss.AdaptiveColor{Light: "#1E293B", Dark: "#CDD6F4"}
	colorTextStrong = lipgloss.AdaptiveColor{Light: "#0F172A", Dark: "#F5F7FF"}
	colorMuted      = lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#9399B2"}
	colorSubtle     = lipgloss.AdaptiveColor{Light: "#94A3B8", Dark: "#585B70"}
	colorBorder     = lipgloss.AdaptiveColor{Light: "#CBD5E1", Dark: "#3B3F56"}
	colorSurface    = lipgloss.AdaptiveColor{Light: "#F1F5F9", Dark: "#1E2030"}
	colorSurfaceHi  = lipgloss.AdaptiveColor{Light: "#E2E8F0", Dark: "#2A2E45"}
	colorWhite      = lipgloss.Color("#FFFFFF")
	colorDarkText   = lipgloss.Color("#11111B")
)

var (
	synGutter = lipgloss.NewStyle().Foreground(colorSubtle)
	synKey    = lipgloss.NewStyle().Foreground(colorSecondary)
	synString = lipgloss.NewStyle().Foreground(colorSuccess)
	synNumber = lipgloss.NewStyle().Foreground(colorWarning)
	synBool   = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	synPunct  = lipgloss.NewStyle().Foreground(colorMuted)
	synSecret = lipgloss.NewStyle().Foreground(colorWarning).Italic(true)
	synTime   = lipgloss.NewStyle().Foreground(colorSubtle)
	synTag    = lipgloss.NewStyle().Foreground(colorAccent)
)

var (
	styleAccountPillActive = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	styleAccountPillEmpty = lipgloss.NewStyle().
				Foreground(colorWarning).
				Background(colorWarningBg).
				Padding(0, 1)

	styleRunningPill = lipgloss.NewStyle().
				Foreground(colorSecondary).
				Background(colorSurfaceHi).
				Bold(true).
				Padding(0, 1)

	styleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorDarkText).
			Background(colorPrimary).
			Padding(0, 2)

	styleTabInactive = lipgloss.NewStyle().
				Foreground(colorMuted).
				Background(colorSurface).
				Padding(0, 2)

	styleHeaderRule = lipgloss.NewStyle().
			Foreground(colorBorder)

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1)

	stylePanelFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	stylePanelTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	stylePanelTitleDim = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorMuted)

	styleSectionTitle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorAccent)

	styleText       = lipgloss.NewStyle().Foreground(colorText)
	styleTextStrong = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	styleMuted      = lipgloss.NewStyle().Foreground(colorMuted)
	styleSubtle     = lipgloss.NewStyle().Foreground(colorSubtle)
	styleAccent     = lipgloss.NewStyle().Bold(true).Foreground(colorPrimary)
	styleSuccess    = lipgloss.NewStyle().Bold(true).Foreground(colorSuccess)
	styleWarning    = lipgloss.NewStyle().Bold(true).Foreground(colorWarning)
	styleDanger     = lipgloss.NewStyle().Bold(true).Foreground(colorDanger)

	styleCursorActive   = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	styleCursorInactive = lipgloss.NewStyle().Foreground(colorSubtle)

	styleCheckboxOn  = lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	styleCheckboxOff = lipgloss.NewStyle().Foreground(colorSubtle)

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

	styleBadgeMuted = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface).
			Padding(0, 1)

	styleBadgePrimary = lipgloss.NewStyle().
				Foreground(colorDarkText).
				Background(colorPrimary).
				Bold(true).
				Padding(0, 1)

	styleBadgeViolet = lipgloss.NewStyle().
				Foreground(colorDarkText).
				Background(colorAccent).
				Bold(true).
				Padding(0, 1)

	styleBtnActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorDarkText).
			Background(colorPrimary).
			Padding(0, 2)

	styleBtnDangerActive = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorWhite).
				Background(colorDanger).
				Padding(0, 2)

	styleBtnInactive = lipgloss.NewStyle().
				Foreground(colorMuted).
				Background(colorSurfaceHi).
				Padding(0, 2)

	styleModalBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorPrimary).
			Padding(1, 2)

	styleModalDanger = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorDanger).
				Padding(1, 2)

	styleInputFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	styleInputBlurred = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorBorder).
				Padding(0, 1)

	styleKeyCap = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary).
			Background(colorPrimaryBg).
			Padding(0, 1)

	styleKeyDesc = lipgloss.NewStyle().
			Foreground(colorMuted)

	styleToastSuccess = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	styleToastError = lipgloss.NewStyle().
			Foreground(colorDanger).
			Background(colorDangerBg).
			Bold(true).
			Padding(0, 1)

	styleToastInfo = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Background(colorSurfaceHi).
			Bold(true).
			Padding(0, 1)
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
	if maxWidth == 1 {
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
	if width < 4 {
		width = 4
	}
	ratio := 0.0
	if total > 0 {
		ratio = float64(done) / float64(total)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
	}
	var bar progress.Model
	if total > 0 && done >= total {
		bar = progress.New(
			progress.WithGradient("#34D399", "#A6E3A1"),
			progress.WithoutPercentage(),
		)
	} else {
		bar = progress.New(
			progress.WithGradient("#7C3AED", "#74C7EC"),
			progress.WithoutPercentage(),
		)
	}
	bar.Width = width
	bar.EmptyColor = "#3B3F56"
	return bar.ViewAs(ratio)
}

func statusBadge(status string) string {
	label := labels[status]
	if label == "" {
		label = clean(status)
	}
	switch status {
	case "running":
		return styleBadgeInfo.Render(label)
	case "success":
		return styleBadgeSuccess.Render(label)
	case "failed":
		return styleBadgeDanger.Render(label)
	case "pending", "stopping":
		return styleBadgeWarn.Render(label)
	default:
		return styleBadgeMuted.Render(label)
	}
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
		return strings.Join(hints, "  ")
	}
	var out []string
	used := 0
	for _, h := range hints {
		w := lipgloss.Width(h)
		sep := 0
		if len(out) > 0 {
			sep = 2
		}
		if used+sep+w > maxWidth && len(out) > 0 {
			break
		}
		out = append(out, h)
		used += sep + w
	}
	return strings.Join(out, "  ")
}

func renderEmptyState(title, subtitle string, width, height int) string {
	body := lipgloss.JoinVertical(
		lipgloss.Center,
		styleTextStrong.Render(title),
		"",
		styleMuted.Render(subtitle),
	)
	return lipgloss.Place(max(10, width), max(5, height), lipgloss.Center, lipgloss.Center, body)
}

func renderRow(selected, focused bool, width int, content string) string {
	if width < 6 {
		width = 6
	}
	if selected {
		if focused {
			return styleCursorActive.Render("> ") + padRight(content, width-2)
		}
		return styleCursorInactive.Render("| ") + padRight(content, width-2)
	}
	return "  " + padRight(content, width-2)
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
