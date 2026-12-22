package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
)

type batchView struct {
	kindKey  string
	kind     string
	total    int
	cancel   context.CancelFunc
	events   chan tea.Msg
	logs     []string
	offset   int
	progress map[string]activity.ProgressUpdate
	current  string
	result   *activity.RunSummary
}

type logLine string

func (m *appModel) beginBatch(user config.Batch) tea.Cmd {
	if m.batch != nil || len(user.Courses) == 0 {
		return nil
	}
	m.stopRequests()
	m.stopPrefetch()
	m.modal = modalNone
	ctx, cancel := context.WithCancel(m.ctx)
	b := &batchView{kindKey: user.Kind, kind: labels[user.Kind], total: len(user.Courses), cancel: cancel, events: make(chan tea.Msg, 64), progress: map[string]activity.ProgressUpdate{}}
	m.batch = b
	cfg := m.client.settings.AppConfig
	send := func(msg tea.Msg) {
		select {
		case b.events <- msg:
		case <-ctx.Done():
		}
	}
	m.workers.Go(func() {
		defer close(b.events)
		defer cancel()
		result := m.client.run(ctx, user, cfg, func(line string) { send(logLine(line)) }, func(p activity.ProgressUpdate) { send(p) })
		select {
		case b.events <- result:
		case <-m.ctx.Done():
		}
	})
	return b.next
}

func (b *batchView) next() tea.Msg { return <-b.events }

func (m *appModel) updateBatch(msg tea.Msg) tea.Cmd {
	b := m.batch
	switch v := msg.(type) {
	case tea.KeyMsg:
		switch v.String() {
		case "q":
			b.cancel()
			return tea.Quit
		case "x":
			if b.result == nil {
				b.cancel()
			}
		case "up", "k":
			b.offset = min(max(0, len(b.logs)-1), b.offset+1)
		case "down", "j":
			b.offset = max(0, b.offset-1)
		case "end", "G":
			b.offset = 0
		case "home", "g":
			b.offset = max(0, len(b.logs)-1)
		case "esc", "enter":
			if b.result != nil {
				m.batch = nil
				return m.loadCatalog(true)
			}
		}
	case logLine:
		b.logs = append(b.logs, safeLog(string(v)))
		if len(b.logs) > 500 {
			b.logs = b.logs[1:]
		}
		if b.offset > 0 {
			b.offset = min(len(b.logs)-1, b.offset+1)
		}
		return b.next
	case activity.ProgressUpdate:
		b.progress[v.CourseKey] = v
		b.current = v.CourseKey
		return b.next
	case activity.RunSummary:
		b.result = &v
		b.offset = 0
		if len(v.Failures) > 0 {
			b.logs = append(b.logs, "失败明细")
			for _, line := range v.Failures {
				b.logs = append(b.logs, "失败  "+safeLog(line))
			}
		}
		if errors.Is(v.Err, context.Canceled) {
			b.logs = append(b.logs, "失败  已取消")
		} else if v.Err != nil && len(v.Failures) == 0 {
			b.logs = append(b.logs, "失败  "+safeLog(v.Err.Error()))
		}
	}
	return nil
}

func (m *appModel) batchView() (string, []string) {
	b := m.batch
	h, w := m.contentHeight(), m.width
	state := styleBadgeInfo.Render(m.spinner.View() + " 进行中")
	hints := []string{
		keyHint("↑↓", "日志"),
		keyHint("G", "跟随"),
		keyHint("x", "停止"),
		keyHint("q", "退出"),
	}
	completed, failed, finished := 0, 0, 0
	current := "正在获取课程"
	if result := b.result; result != nil {
		completed, failed = result.CompletedUnits, result.FailedUnits
		finished = result.CompletedCourses + result.FailedCourses
		current = fmt.Sprintf("课程   已完成 %d   失败 %d", result.CompletedCourses, result.FailedCourses)
		state = styleBadgeSuccess.Render("已完成")
		if result.Err != nil || result.FailedCourses > 0 || failed > 0 {
			state = styleBadgeDanger.Render("失败")
		}
		hints = []string{
			keyHint("↑↓", "查看日志"),
			keyHint("Enter", "返回课程"),
			keyHint("q", "退出"),
		}
	} else {
		for _, p := range b.progress {
			completed += p.CompletedUnits
			failed += p.FailedUnits
			if p.CourseFinished {
				finished++
			}
		}
		if p, ok := b.progress[b.current]; ok {
			current = strings.TrimSpace(strings.Join([]string{p.CurrentCourse, p.CurrentChapter, p.CurrentTitle, p.Message}, "  "))
		}
	}
	kindTag := kindBadge(b.kindKey)
	if b.kindKey == "" && b.kind != "" {
		kindTag = styleBadgePrimary.Render(b.kind)
	}
	heading := fmt.Sprintf("%s %s  %s", state, kindTag, styleTextStrong.Render(fmt.Sprintf("%d/%d 门", finished, b.total)))
	failStyle := styleMuted
	if failed > 0 {
		failStyle = styleDanger
	}
	stats := styleSuccess.Render(fmt.Sprintf("完成 %d", completed)) + "  " + failStyle.Render(fmt.Sprintf("失败 %d", failed))
	if lipgloss.Width(heading)+lipgloss.Width(stats)+1 <= w-4 {
		heading = spread(heading, stats, w-4)
	}
	lines := []string{heading, styleTextStrong.Render(truncateDisplay(current, w-4))}
	if h >= 12 {
		lines = append(lines, renderProgressBar(finished, b.total, w-4))
	}
	top := len(lines) + 2
	logHeader := stylePanelTitle.Render("实时日志")
	if b.offset > 0 {
		logHeader += " " + styleBadgeWarn.Render("↑ 已暂停")
	}
	count := h - top - 3
	start := max(0, len(b.logs)-count-b.offset)
	end := min(len(b.logs), start+count)
	logContent := "等待任务开始"
	if len(b.logs) > 0 {
		logContent = highlightLogLines(b.logs[start:end], w-4)
	}
	logView := logHeader + "\n" + logContent
	return panel(lines, true, w, top) + "\n" + stylePanel.Width(w-2).Height(h-top-2).Render(logView), hints
}
