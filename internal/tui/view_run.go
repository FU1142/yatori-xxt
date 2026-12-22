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
	lanes    [config.MaxWorkerCount]activity.ProgressUpdate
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
		if v.WorkerID > 0 {
			if v.Message == "进行中" && !v.CourseFinished {
				b.lanes[v.WorkerID-1] = v
			} else {
				b.lanes[v.WorkerID-1] = activity.ProgressUpdate{}
			}
		}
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
			b.logs = append(b.logs, "已取消")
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
	active := 0
	if result := b.result; result != nil {
		completed, failed = result.CompletedUnits, result.FailedUnits
		finished = result.CompletedCourses + result.FailedCourses

		state = styleBadgeSuccess.Render("已完成")
		if errors.Is(result.Err, context.Canceled) {
			state = styleBadgeWarn.Render("已取消")
		} else if result.Err != nil || result.FailedCourses > 0 || failed > 0 {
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
		for _, lane := range b.lanes {
			if lane.CourseKey != "" {
				active++
			}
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
	inner := w - 4
	lines := []string{heading}
	if result := b.result; result != nil {
		lines = append(lines, styleTextStrong.Render(fmt.Sprintf("课程   已完成 %d   失败 %d", result.CompletedCourses, result.FailedCourses)))
		if h >= 12 {
			lines = append(lines, renderProgressBar(finished, b.total, inner))
		}
	} else {
		limit := m.client.settings.AppConfig.ExecutionWorkers(b.kindKey)
		rows := max(1, (h-6)/2)
		if rows > 1 || active == 0 {
			label := styleAccent.Render(fmt.Sprintf("并发 %d/%d", active, limit))
			detail := fmt.Sprintf("待开始 %d", b.total-len(b.progress))
			if active == 0 {
				detail = "正在获取课程"
				if len(b.progress) > 0 {
					detail = "正在汇总"
				}
			} else if active > rows-1 {
				detail = fmt.Sprintf("另有 %d 项进行中", active-rows+1)
			}
			space := inner - lipgloss.Width(label) - lipgloss.Width(detail) - 2
			if limit > 1 && space >= limit && active > 0 {
				label += " " + b.laneStrip(limit, space)
			}
			lines = append(lines, spread(label, styleMuted.Render(detail), inner))
			rows--
		}
		for i, lane := range b.lanes {
			if rows == 0 {
				break
			}
			if lane.CourseKey != "" {
				p := b.progress[lane.CourseKey]
				p.CurrentTitle, p.CurrentChapter = lane.CurrentTitle, lane.CurrentChapter
				lines = append(lines, courseLane(i+1, p, inner))
				rows--
			}
		}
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

func courseLane(slot int, p activity.ProgressUpdate, width int) string {
	done := p.CompletedUnits + p.FailedUnits
	stat := "准备中"
	if p.TotalUnits > 0 {
		stat = fmt.Sprintf("%d/%d", done, p.TotalUnits)
	}
	lead := styleAccent.Render(fmt.Sprintf("%02d ", slot))
	tail := styleSecondary.Render(stat)
	if p.FailedUnits > 0 {
		tail = styleDanger.Render(stat + fmt.Sprintf(" 失败 %d", p.FailedUnits))
	}
	if width >= 48 {
		tail = padRight(tail, 14)
	}
	room := width - lipgloss.Width(lead) - lipgloss.Width(tail) - 2
	barWidth := min(32, room/3)
	nameWidth := room - barWidth
	title := strings.TrimSpace(p.CurrentTitle + "  " + p.CurrentChapter)
	name := truncateDisplay(p.CurrentCourse, nameWidth)
	if title != "" && nameWidth >= 12 {
		name = truncateDisplay(p.CurrentCourse, nameWidth/2)
		name += "  " + styleMuted.Render(truncateDisplay(title, nameWidth-lipgloss.Width(name)-2))
	}
	return lead + padRight(name, nameWidth) + " " + renderProgressBar(done, p.TotalUnits, barWidth) + " " + tail
}

func (b *batchView) laneStrip(limit, width int) string {
	var strip strings.Builder
	for i := 0; i < limit; i++ {
		n := (i+1)*width/limit - i*width/limit
		if i > 0 && width >= 4*limit {
			strip.WriteString(styleSubtle.Render("│"))
			n--
		}
		if b.lanes[i].CourseKey == "" {
			strip.WriteString(styleSubtle.Render(strings.Repeat("┄", n)))
			continue
		}
		p := b.progress[b.lanes[i].CourseKey]
		done := (p.CompletedUnits + p.FailedUnits) * n / max(1, p.TotalUnits)
		strip.WriteString(styleSuccess.Render(strings.Repeat("━", done)))
		if done < n {
			strip.WriteString(styleAccent.Render("▶") + styleSubtle.Render(strings.Repeat("─", n-done-1)))
		}
	}
	return strip.String()
}
