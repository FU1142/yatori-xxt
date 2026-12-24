package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func TestAssessmentDeadlineDisplay(t *testing.T) {
	yes, no := true, false
	past := time.Date(2020, 1, 1, 12, 0, 0, 0, time.Local).UnixMilli()
	for _, tc := range []struct {
		name             string
		work             aggregation.Work
		status, deadline string
		selectable       bool
	}{
		{"unknown", aggregation.Work{Status: "未交"}, "未交", "截止时间：未知", true},
		{"dated", aggregation.Work{Status: "未交", EndAt: past, CanSubmit: &yes}, "未交", "截止时间：2020年01月01日", true},
		{"closed", aggregation.Work{Status: "未交", EndAt: past, CanSubmit: &no}, "已截止", "", false},
		{"complete", aggregation.Work{Status: "已完成", EndAt: past}, "已完成", "", false},
		{"review", aggregation.Work{Status: "待批阅", EndAt: past}, "待批阅", "", false},
		{"complete unknown", aggregation.Work{Status: "已完成"}, "已完成", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.work.Name = "作业"
			rows := contentRows(&course.Detail{Course: aggregation.Course{Key: "a"}, Works: []aggregation.Work{tc.work}})
			r := rows[0]
			if r.status != tc.status || r.deadline != tc.deadline || (r.id != "") != tc.selectable {
				t.Fatalf("row=%+v", r)
			}
		})
	}
}

func TestProgressShapeAndBounds(t *testing.T) {
	for _, tc := range []struct{ done, total, width int }{{0, 0, 24}, {0, 10, 24}, {5, 10, 24}, {10, 10, 24}, {20, 10, 24}, {-1, 10, 24}, {1, 1, 1}, {1, 1, 3}} {
		bar := renderProgressBar(tc.done, tc.total, tc.width)
		if lipgloss.Width(bar) != tc.width || lipgloss.Height(bar) != 1 || strings.ContainsAny(bar, "━─█░") {
			t.Fatalf("bar=%s", bar)
		}
		if tc.done >= tc.total && tc.total > 0 && strings.Contains(bar, "▱") {
			t.Fatal(bar)
		}
		if tc.done <= 0 && strings.Contains(bar, "▰") {
			t.Fatal(bar)
		}
	}
}

func TestFixedDarkTheme(t *testing.T) {
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	lipgloss.SetColorProfile(termenv.TrueColor)
	render := func() string {
		return styleText.Render("正文") + renderProgressBar(5, 10, 24) + renderProgressBar(10, 10, 24)
	}
	lipgloss.SetHasDarkBackground(true)
	want := render()
	lipgloss.SetHasDarkBackground(false)
	if render() != want || !strings.HasPrefix(want, lipgloss.NewStyle().Foreground(lipgloss.Color("#CDD6F4")).Render("正文")) {
		t.Fatal("正文和进度条应始终使用深色主题")
	}
}

func TestProgressGradientAndCompactCourseWidth(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	for _, done := range []int{5, 10} {
		bar := renderProgressBar(done, 10, 24)
		if strings.Count(bar, "\x1b[38;2;") < 10 {
			t.Fatalf("missing true color gradient %q", bar)
		}
	}
	m := sampleModel(t)
	view := m.detailPanel(100, 30)
	for _, line := range strings.Split(view, "\n") {
		if strings.ContainsAny(line, "▰▱") && strings.Count(line, "▰")+strings.Count(line, "▱") != 36 {
			t.Fatal(line)
		}
	}
}

func TestReviewStatusUsesCompletedColor(t *testing.T) {
	for _, status := range []string{"待批阅", "已完成", "已交", "已批阅"} {
		if statusColor(status) != colorSuccess {
			t.Fatalf("%s should be green", status)
		}
	}
	for _, status := range []string{"待做", "未交", "待重做"} {
		if statusColor(status) != colorWarning {
			t.Fatalf("%s should retain warning color", status)
		}
	}
	if statusColor("已截止") != colorMuted {
		t.Fatal("closed status should remain muted")
	}
}

func TestMixedRowHeightScroll(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	m := sampleModel(t)
	m.rows = nil
	for i := 0; i < 30; i++ {
		r := contentRow{title: string(rune('甲'+i)) + strings.Repeat("作业标题", 12), status: "待批阅", kind: 1}
		if i%2 == 0 {
			r.status = "未交"
			r.deadline = "截止时间：未知"
		}
		m.rows = append(m.rows, r)
	}
	press(m, "left", "down", "right", "right")
	for i := range m.rows {
		if i > 0 {
			press(m, "down")
		}
		view := m.detailPanel(60, 20)
		title := truncateDisplay(m.rows[i].title, 56-1-lipgloss.Width("    "+m.rows[i].status))
		highlight := lipgloss.NewStyle().Foreground(colorTextStrong).Background(colorPrimaryBg).Bold(true).Render(title)
		if !strings.Contains(view, highlight) || lipgloss.Width(view) > 60 || lipgloss.Height(view) > 20 || strings.Contains(view, "▸") {
			t.Fatal(view)
		}
	}
}

func TestCourseDetailCompactSpacing(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	m := sampleModel(t)
	for _, emptyChapters := range []bool{false, true} {
		if emptyChapters {
			m.detail.Chapters.Knowledge = nil
		}
		for _, height := range []int{18, 32, 50} {
			view := m.detailPanel(80, height)
			lines := strings.Split(view, "\n")
			teacher, progress, deadline, chapters := -1, -1, -1, -1
			for i, line := range lines {
				switch {
				case strings.Contains(line, "李老师"):
					teacher = i
				case strings.Contains(line, "章节任务点"):
					progress = i
				case strings.Contains(line, "课程截止"):
					deadline = i
				case strings.Contains(line, "章节 2") || strings.Contains(line, "章节 0"):
					chapters = i
				}
			}
			if teacher < 0 || progress != teacher+2 || deadline < 0 || chapters != deadline+2 {
				t.Fatalf("unexpected spacing at height %d: %s", height, view)
			}
			for _, i := range []int{teacher + 1, deadline + 1} {
				if strings.Trim(lines[i], " │") != "" {
					t.Fatalf("expected blank line: %q", lines[i])
				}
			}
			if strings.Contains(view, "作业一") || strings.Contains(view, "期中") {
				t.Fatal(view)
			}
		}
	}
}

func TestChapterTreeAndAssessmentStats(t *testing.T) {
	m := sampleModel(t)
	m.detail.Chapters.Knowledge = []aggregation.KnowledgeItem{
		{ID: 1, Label: "1", Name: "第一章", PointTotal: 3, PointFinished: 1},
		{ID: 11, ParentNodeID: 1, Label: "1.1", Name: "极限", PointTotal: 2, PointFinished: 1},
		{ID: 12, ParentNodeID: 1, Label: "1.2", Name: "连续", PointTotal: 1, PointFinished: 0},
		{ID: 2, Label: "2", Name: "第二章", PointTotal: 2, PointFinished: 2},
	}
	view := m.detailPanel(60, 20)
	for _, want := range []string{"├", "╰", "1 第一章", "1.1 极限", "1.2 连续", "2 第二章", "1/3", "2/2"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	m.mode = 1
	workView := m.detailPanel(60, 20)
	if !strings.Contains(workView, "1/2 50%") {
		t.Fatalf("missing work completion stat: %s", workView)
	}
	listWorkView := m.listPanel(36, 20)
	if !strings.Contains(listWorkView, "1/2 50%") {
		t.Fatalf("missing work stat in course list: %s", listWorkView)
	}
	m.mode = 2
	examView := m.detailPanel(60, 20)
	if !strings.Contains(examView, "0/1 0%") {
		t.Fatalf("missing exam completion stat: %s", examView)
	}
	listExamView := m.listPanel(36, 20)
	if !strings.Contains(listExamView, "0/1 0%") {
		t.Fatalf("missing exam stat in course list: %s", listExamView)
	}
	cmd := m.startPrefetch()
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
	if _, ok := m.courseStats["b"]; !ok {
		t.Fatalf("prefetch did not populate second course stats: %+v", m.courseStats)
	}
}
