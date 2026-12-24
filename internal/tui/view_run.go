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

type workerLane struct {
	activity.ProgressUpdate
	completed, failed int
}

type batchView struct {
	kindKey  string
	kind     string
	total    int
	cancel   context.CancelFunc
	events   chan tea.Msg
	logs     []string
	offset   int
	progress map[string]activity.ProgressUpdate
	lanes    [config.MaxWorkerCount]workerLane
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
			lane := &b.lanes[v.WorkerID-1]
			if !v.CourseFinished && v.Message == "进行中" {
				lane.ProgressUpdate = v
			} else {
				if !v.CourseFinished && lane.CourseKey == v.CourseKey && lane.TotalUnits > 0 {
					switch v.Message {
					case "已完成":
						lane.completed++
					case "失败":
						lane.failed++
					}
				}
				lane.ProgressUpdate = activity.ProgressUpdate{}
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
		if v.Err != nil && !errors.Is(v.Err, context.Canceled) && len(v.Failures) == 0 {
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
	active, running, total, ready := 0, 0, 0, 0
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
			total += p.TotalUnits
			if p.TotalUnits > 0 || p.CourseFinished {
				ready++
			}
			completed += p.CompletedUnits
			failed += p.FailedUnits
			if p.CourseFinished {
				finished++
			}
		}
		for _, lane := range b.lanes {
			if lane.CourseKey != "" {
				active++
				if lane.TotalUnits > 0 {
					running++
				}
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
		done := completed + failed
		rows := max(1, h-11)
		if total == 0 && h >= 12 {
			rows++
		}
		label := fmt.Sprintf("正在处理 %d 项", active)
		detail := fmt.Sprintf("还有 %d 项排队中", total-done-running)
		if total == 0 {
			detail = "正在获取课程"
			if len(b.progress) > 0 {
				detail = "正在准备"
			}
			if ready == b.total {
				detail = "正在汇总"
			}
		}
		if active > rows {
			detail += fmt.Sprintf("  另有 %d 项进行中", active-rows)
		}
		if h >= 10 {
			capacity := fmt.Sprintf("  最多同时处理 %d 项", limit)
			if lipgloss.Width(label+capacity+detail)+1 <= inner {
				label += capacity
			} else if lipgloss.Width(label+detail)+1 > inner && total > 0 {
				label = fmt.Sprintf("进行中 %d 项", active)
				detail = fmt.Sprintf("排队中 %d 项", total-done-running)
			}
			lines = append(lines, spread(styleAccent.Render(label), styleMuted.Render(truncateDisplay(detail, inner-lipgloss.Width(label)-1)), inner))
		}
		if h >= 11 && total > 0 {
			stat := fmt.Sprintf("总进度 %d/%d  %s", done, total, formatPercent(done, total))
			if ready < b.total {
				stat = fmt.Sprintf("已找到 %d 项，已处理 %d 项", total, done)
			}
			if width := inner - lipgloss.Width(stat) - 1; width > 0 {
				stat += " " + renderProgressBar(done, total, width)
			} else {
				stat = truncateDisplay(stat, inner)
			}
			lines = append(lines, stat)
		}
		for i, lane := range b.lanes {
			if rows == 0 {
				break
			}
			if lane.CourseKey != "" {
				lines = append(lines, courseLane(i+1, lane, inner))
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

func courseLane(slot int, p workerLane, width int) string {
	lead := styleAccent.Render(fmt.Sprintf("线程%-2d  ", slot))
	tail := styleSecondary.Render("准备中")
	if p.TotalUnits > 0 {
		summary := fmt.Sprintf("已完成 %d 项", p.completed)
		tail = styleSecondary.Render(summary)
		if p.failed > 0 {
			tail = styleDanger.Render(summary + fmt.Sprintf("，失败 %d 项", p.failed))
		}
	} else if p.CurrentTitle != "" {
		tail = styleMuted.Render("正在查找任务")
	}
	nameWidth := width - lipgloss.Width(lead) - lipgloss.Width(tail) - 1
	if nameWidth < 12 {
		tail = ""
		nameWidth = width - lipgloss.Width(lead) - 1
	}
	title := strings.TrimSpace(p.CurrentTitle + "  " + p.CurrentChapter)
	name := truncateDisplay(p.CurrentCourse, nameWidth)
	if title != "" && nameWidth >= 12 {
		name = truncateDisplay(p.CurrentCourse, nameWidth/2)
		name += "  " + styleMuted.Render(truncateDisplay(title, nameWidth-lipgloss.Width(name)-2))
	}
	return lead + padRight(name, nameWidth) + " " + tail
}
