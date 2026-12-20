package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colorPrimary   = lipgloss.AdaptiveColor{Light: "#5B4FCF", Dark: "#8B7CF6"}
	colorPrimaryBg = lipgloss.AdaptiveColor{Light: "#EAE7FF", Dark: "#272347"}
	colorSecondary = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorSuccess   = lipgloss.AdaptiveColor{Light: "#059669", Dark: "#34D399"}
	colorSuccessBg = lipgloss.AdaptiveColor{Light: "#DCFCE7", Dark: "#0E2E24"}
	colorWarning   = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	colorWarningBg = lipgloss.AdaptiveColor{Light: "#FEF3C7", Dark: "#33260F"}
	colorDanger    = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	colorDangerBg  = lipgloss.AdaptiveColor{Light: "#FEE2E2", Dark: "#3B171D"}

	colorText       = lipgloss.AdaptiveColor{Light: "#1E293B", Dark: "#E2E8F0"}
	colorTextStrong = lipgloss.AdaptiveColor{Light: "#0F172A", Dark: "#F8FAFC"}
	colorMuted      = lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#94A3B8"}
	colorSubtle     = lipgloss.AdaptiveColor{Light: "#94A3B8", Dark: "#475569"}
	colorBorder     = lipgloss.AdaptiveColor{Light: "#CBD5E1", Dark: "#334155"}
	colorSurface    = lipgloss.AdaptiveColor{Light: "#F1F5F9", Dark: "#1E293B"}
	colorWhite      = lipgloss.Color("#FFFFFF")
)

var (
	styleBrandBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorWhite).
			Background(colorPrimary).
			Padding(0, 1)

	styleBrandSub = lipgloss.NewStyle().
			Foreground(colorMuted).
			PaddingLeft(1)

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
				Background(colorSurface).
				Bold(true).
				Padding(0, 1)

	styleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorWhite).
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

	styleSectionTitle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorSecondary)

	styleText       = lipgloss.NewStyle().Foreground(colorText)
	styleTextStrong = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	styleMuted      = lipgloss.NewStyle().Foreground(colorMuted)
	styleSubtle     = lipgloss.NewStyle().Foreground(colorSubtle)
	styleAccent     = lipgloss.NewStyle().Bold(true).Foreground(colorPrimary)
	styleSuccess    = lipgloss.NewStyle().Bold(true).Foreground(colorSuccess)
	styleWarning    = lipgloss.NewStyle().Bold(true).Foreground(colorWarning)
	styleDanger     = lipgloss.NewStyle().Bold(true).Foreground(colorDanger)

	styleRowSelected = lipgloss.NewStyle().
				Background(colorPrimaryBg).
				Foreground(colorTextStrong).
				Bold(true)

	styleCursorBar = lipgloss.NewStyle().
			Foreground(colorPrimary).
			Background(colorPrimaryBg).
			Bold(true)

	styleCheckboxOn  = lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	styleCheckboxOff = lipgloss.NewStyle().Foreground(colorSubtle)

	styleBadgeSuccess = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Background(colorSuccessBg).
				Bold(true).
				Padding(0, 1)

	styleBadgeInfo = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Background(colorSurface).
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
				Foreground(colorWhite).
				Background(colorPrimary).
				Bold(true).
				Padding(0, 1)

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
			Background(colorSurface).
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
		return "…"
	}
	return runewidth.Truncate(s, maxWidth, "…")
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
	filled := int(ratio*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	empty := width - filled
	fillColor := colorSecondary
	if total > 0 && done >= total {
		fillColor = colorSuccess
	}
	barFilled := lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat("━", filled))
	barEmpty := lipgloss.NewStyle().Foreground(colorBorder).Render(strings.Repeat("─", empty))
	return barFilled + barEmpty
}

func statusBadge(status string) string {
	label := labels[status]
	if label == "" {
		label = clean(status)
	}
	switch status {
	case "running":
		return styleBadgeInfo.Render("● " + label)
	case "success":
		return styleBadgeSuccess.Render("✓ " + label)
	case "failed":
		return styleBadgeDanger.Render("✗ " + label)
	case "pending", "stopping":
		return styleBadgeWarn.Render("◐ " + label)
	default:
		return styleBadgeMuted.Render("○ " + label)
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

func renderEmptyState(icon, title, subtitle string, width, height int) string {
	body := lipgloss.JoinVertical(
		lipgloss.Center,
		styleAccent.Render(icon),
		"",
		styleTextStrong.Render(title),
		styleMuted.Render(subtitle),
	)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, body)
}

func renderRow(selected bool, width int, content string) string {
	if width < 6 {
		width = 6
	}
	if selected {
		prefix := styleCursorBar.Render("▍ ")
		inner := padRight(content, width-2)
		return prefix + styleRowSelected.Width(width-2).Render(inner)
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
