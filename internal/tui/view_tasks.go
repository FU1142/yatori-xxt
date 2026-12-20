package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/model"
)

func (m *appModel) loadTasksCmd(accountID string, page int) tea.Cmd {
	m.tasksLoading = true
	return func() tea.Msg {
		var rows []model.TaskPO
		err := m.client.db.
			Where("account_id = ?", accountID).
			Order("created_at DESC, id DESC").
			Limit(11).
			Offset(page * 10).
			Find(&rows).Error
		if err != nil {
			return tasksLoadedMsg{accountID: accountID, page: page, err: err}
		}
		hasMore := len(rows) > 10
		if hasMore {
			rows = rows[:10]
		}
		return tasksLoadedMsg{
			accountID: accountID,
			page:      page,
			rows:      rows,
			hasMore:   hasMore,
		}
	}
}

func (m *appModel) loadTaskLogsCmd(taskID string) tea.Cmd {
	return func() tea.Msg {
		lines, err := m.client.taskLogs(taskID)
		return taskLogsLoadedMsg{taskID: taskID, lines: lines, err: err}
	}
}

func (m *appModel) syncTaskInspectorContent(gotoBottom bool) {
	if len(m.tasks) == 0 || m.taskCursor >= len(m.tasks) {
		m.taskLogView.SetContent("")
		return
	}
	w := max(20, m.taskLogView.Width)
	if m.taskInspectJSON {
		m.taskLogView.SetContent(highlightJSON(m.tasks[m.taskCursor].ConfigSnapshotJSON, w))
		m.taskLogView.GotoTop()
		return
	}
	m.taskLogView.SetContent(highlightLogLines(m.taskLogLines, w))
	if gotoBottom {
		m.taskLogView.GotoBottom()
	}
}

func (m *appModel) updateTasks(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	acc, ok := m.activeAccount()
	if !ok {
		switch msg.String() {
		case "enter", "a", " ":
			return m, m.switchTab(tabAccounts)
		case "left":
			return m, m.switchTab(tabCourses)
		case "right":
			return m, m.switchTab(tabSettings)
		}
		return m, nil
	}

	if len(m.tasks) == 0 {
		switch msg.String() {
		case "left":
			return m, m.switchTab(tabCourses)
		case "right":
			return m, m.switchTab(tabSettings)
		case "r":
			return m, m.loadTasksCmd(acc.ID, m.tasksPage)
		}
		return m, nil
	}

	if m.taskFocusLogs {
		switch msg.String() {
		case "esc", "left", "h":
			m.taskFocusLogs = false
			return m, nil
		case "right", "l":
			return m, m.switchTab(tabSettings)
		case "v":
			m.taskInspectJSON = !m.taskInspectJSON
			m.syncTaskInspectorContent(!m.taskInspectJSON && m.taskAutoFollow)
			return m, nil
		case " ":
			if !m.taskInspectJSON {
				m.taskAutoFollow = !m.taskAutoFollow
				if m.taskAutoFollow {
					m.taskLogView.GotoBottom()
				}
			}
			return m, nil
		case "g":
			m.taskAutoFollow = false
			m.taskLogView.GotoTop()
			return m, nil
		case "G":
			m.taskAutoFollow = true
			m.taskLogView.GotoBottom()
			return m, nil
		case "r":
			return m, m.loadTaskLogsCmd(m.tasks[m.taskCursor].ID)
		}
		var cmd tea.Cmd
		m.taskLogView, cmd = m.taskLogView.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "left", "h":
		return m, m.switchTab(tabCourses)
	case "right", "l", "enter":
		m.taskFocusLogs = true
		return m, m.loadTaskLogsCmd(m.tasks[m.taskCursor].ID)
	case "up", "k":
		if m.taskCursor > 0 {
			m.taskCursor--
			if m.taskInspectJSON {
				m.syncTaskInspectorContent(false)
			}
			return m, m.loadTaskLogsCmd(m.tasks[m.taskCursor].ID)
		}
	case "down", "j":
		if m.taskCursor < len(m.tasks)-1 {
			m.taskCursor++
			if m.taskInspectJSON {
				m.syncTaskInspectorContent(false)
			}
			return m, m.loadTaskLogsCmd(m.tasks[m.taskCursor].ID)
		}
	case "v":
		m.taskInspectJSON = !m.taskInspectJSON
		m.syncTaskInspectorContent(!m.taskInspectJSON && m.taskAutoFollow)
		return m, nil
	case "r":
		return m, m.loadTasksCmd(acc.ID, m.tasksPage)
	case "]", "n", "pgdown":
		if m.tasksHasMore {
			m.tasksPage++
			m.taskCursor = 0
			return m, m.loadTasksCmd(acc.ID, m.tasksPage)
		}
	case "[", "p", "pgup":
		if m.tasksPage > 0 {
			m.tasksPage--
			m.taskCursor = 0
			return m, m.loadTasksCmd(acc.ID, m.tasksPage)
		}
	case "x", "s":
		row := m.tasks[m.taskCursor]
		title := clean(strings.Join(m.client.taskManager.TaskCourseNames(row), "、"))
		if title == "" {
			title = row.ID
		}
		m.modal = modalStopTask
		m.stopTargetID = row.ID
		m.stopTargetTitle = title
		m.stopConfirmBtn = 0
		m.stopBusy = false
		m.stopErr = ""
		return m, nil
	}
	return m, nil
}

func (m *appModel) renderTasksView() string {
	h := m.contentHeight()
	if _, ok := m.activeAccount(); !ok {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"请先登录学习通账号",
			"切换到账号页完成登录后即可查看任务与日志",
			m.width-6,
			h-4,
		))
	}

	if m.tasksErr != "" && len(m.tasks) == 0 {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"读取任务列表失败",
			m.tasksErr,
			m.width-6,
			h-4,
		))
	}

	if len(m.tasks) == 0 {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"暂无任务",
			"前往课程页勾选课程后即可启动任务",
			m.width-6,
			h-4,
		))
	}

	if m.isWide() {
		leftW := (m.width * 46) / 100
		rightW := m.width - leftW - 1
		left := m.renderTaskListPanel(leftW, h)
		right := m.renderTaskLogPanel(rightW, h)
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}

	topH := max(7, h/2)
	botH := max(6, h-topH)
	return lipgloss.JoinVertical(
		lipgloss.Left,
		m.renderTaskListPanel(m.width, topH),
		m.renderTaskLogPanel(m.width, botH),
	)
}

func (m *appModel) renderTaskListPanel(w, h int) string {
	focused := !m.taskFocusLogs
	innerW := max(20, w-4)
	pageInfo := fmt.Sprintf("第 %d 页", m.tasksPage+1)

	titleStyle := stylePanelTitle
	if !focused {
		titleStyle = stylePanelTitleDim
	}
	title := titleStyle.Render(fmt.Sprintf("任务列表 (%d)", len(m.tasks)))
	rightMeta := styleMuted.Render(pageInfo)
	gap := max(1, innerW-lipgloss.Width(title)-lipgloss.Width(rightMeta))
	header := title + strings.Repeat(" ", gap) + rightMeta

	var lines []string
	lines = append(lines, header, styleHeaderRule.Render(strings.Repeat("─", innerW)))

	maxItems := max(1, (h-4)/2)
	start := 0
	if m.taskCursor >= maxItems {
		start = m.taskCursor - maxItems + 1
	}
	end := min(len(m.tasks), start+maxItems)

	for i := start; i < end; i++ {
		r := m.tasks[i]
		selected := i == m.taskCursor
		p := m.client.taskManager.ProgressSnapshotWithStored(r.ID, r.Status, r.ProgressSnapshotJSON)

		courseNames := clean(strings.Join(m.client.taskManager.TaskCourseNames(r), "、"))
		if courseNames == "" {
			courseNames = "未命名任务"
		}

		kb := kindBadge(r.TaskKind)
		sb := statusBadge(r.Status)
		badges := kb + " " + sb
		badgesW := lipgloss.Width(badges)

		nameAvail := max(8, innerW-2-badgesW-2)
		namePart := truncateDisplay(courseNames, nameAvail)
		nameStyled := styleTextStrong.Render(namePart)
		if selected && focused {
			nameStyled = styleAccent.Render(namePart)
		}
		topGap := max(1, innerW-2-lipgloss.Width(namePart)-badgesW)
		line1 := nameStyled + strings.Repeat(" ", topGap) + badges

		barW := 10
		if innerW < 44 {
			barW = 6
		}
		bar := renderProgressBar(p.CompletedUnits, p.TotalUnits, barW)
		stat := fmt.Sprintf("%d/%d", p.CompletedUnits, p.TotalUnits)
		if p.FailedUnits > 0 {
			stat += " " + styleDanger.Render(fmt.Sprintf("失败 %d", p.FailedUnits))
		}
		detailMsg := clean(strings.TrimSpace(strings.Join([]string{p.CurrentCourse, p.CurrentChapter, p.Message, r.ErrorMessage}, " ")))
		metaAvail := max(6, innerW-2-lipgloss.Width(bar)-lipgloss.Width(stat)-4)
		line2 := bar + " " + styleMuted.Render(stat)
		if detailMsg != "" {
			line2 += "  " + styleMuted.Render(truncateDisplay(detailMsg, metaAvail))
		}

		lines = append(lines,
			renderRow(selected, focused, innerW, line1),
			renderRow(selected, focused, innerW, line2),
		)
	}

	panelStyle := stylePanel
	if focused {
		panelStyle = stylePanelFocused
	}
	return panelStyle.Width(w - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}

func (m *appModel) renderTaskLogPanel(w, h int) string {
	focused := m.taskFocusLogs
	innerW := max(20, w-4)
	r := m.tasks[m.taskCursor]
	p := m.client.taskManager.ProgressSnapshotWithStored(r.ID, r.Status, r.ProgressSnapshotJSON)

	modeLog := styleBadgePrimary.Render("高亮日志")
	modeJSON := styleBadgeMuted.Render("JSON 快照")
	if m.taskInspectJSON {
		modeLog = styleBadgeMuted.Render("高亮日志")
		modeJSON = styleBadgeViolet.Render("JSON 快照")
	}
	leftHeader := modeLog + " " + modeJSON

	rightHeader := ""
	if !m.taskInspectJSON {
		if m.taskAutoFollow {
			rightHeader = styleBadgeSuccess.Render("FOLLOW")
		} else {
			rightHeader = styleBadgeWarn.Render("PAUSED")
		}
	}
	gap := max(1, innerW-lipgloss.Width(leftHeader)-lipgloss.Width(rightHeader))
	header := leftHeader + strings.Repeat(" ", gap) + rightHeader

	summaryLine := fmt.Sprintf(
		"%s  %s  进度 %s (%s)  失败 %s",
		kindBadge(r.TaskKind),
		statusBadge(r.Status),
		styleAccent.Render(fmt.Sprintf("%d/%d", p.CompletedUnits, p.TotalUnits)),
		formatPercent(p.CompletedUnits, p.TotalUnits),
		styleTextStrong.Render(fmt.Sprintf("%d", p.FailedUnits)),
	)

	liveMsg := clean(strings.TrimSpace(strings.Join([]string{p.CurrentCourse, p.CurrentChapter, p.Message}, " ")))
	if liveMsg == "" {
		liveMsg = "等待任务上报进度"
	}
	if r.ErrorMessage != "" {
		liveMsg = styleDanger.Render("错误 " + truncateDisplay(r.ErrorMessage, innerW-6))
	} else {
		liveMsg = styleMuted.Render(truncateDisplay(liveMsg, innerW))
	}

	logBody := m.taskLogView.View()
	if !m.taskInspectJSON {
		if m.taskLogErr != "" {
			logBody = styleDanger.Render(m.taskLogErr)
		} else if len(m.taskLogLines) == 0 {
			logBody = styleMuted.Render("暂无日志输出")
		}
	}

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		summaryLine,
		liveMsg,
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		logBody,
	)

	panelStyle := stylePanel
	if focused {
		panelStyle = stylePanelFocused
	}
	return panelStyle.Width(w - 2).Height(h - 2).Render(content)
}

func (m *appModel) updateStopTaskModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" || msg.String() == "n" || msg.String() == "N" {
		m.modal = modalNone
		return m, nil
	}
	if m.stopBusy {
		return m, nil
	}
	switch msg.String() {
	case "left", "h":
		m.stopConfirmBtn = 0
		return m, nil
	case "right", "l":
		m.stopConfirmBtn = 1
		return m, nil
	case "tab":
		m.stopConfirmBtn = 1 - m.stopConfirmBtn
		return m, nil
	case "y", "Y":
		return m.submitStopTask()
	case "enter", " ":
		if m.stopConfirmBtn == 1 {
			m.modal = modalNone
			return m, nil
		}
		return m.submitStopTask()
	}
	return m, nil
}

func (m *appModel) submitStopTask() (tea.Model, tea.Cmd) {
	m.stopBusy = true
	m.stopErr = ""
	id := m.stopTargetID
	return m, func() tea.Msg {
		err := m.client.taskManager.StopTask(id)
		return taskStoppedMsg{taskID: id, err: err}
	}
}

func (m *appModel) renderStopTaskModal() string {
	boxW := min(max(46, m.width-20), 58)
	innerW := boxW - 6

	stopBtn := styleBtnDangerActive.Render(" 确认停止 ")
	cancelBtn := styleBtnInactive.Render(" 取消 ")
	if m.stopConfirmBtn == 1 {
		stopBtn = styleBtnInactive.Render(" 确认停止 ")
		cancelBtn = styleBtnActive.Render(" 取消 ")
	}

	var lines []string
	lines = append(lines,
		styleDanger.Render("停止任务"),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleText.Render("确定要停止以下任务吗？"),
		styleTextStrong.Render(truncateDisplay(m.stopTargetTitle, innerW)),
		"",
		"  "+stopBtn+"   "+cancelBtn,
	)
	if m.stopBusy {
		lines = append(lines, "", m.spinner.View()+" "+styleWarning.Render("正在停止任务"))
	}
	if m.stopErr != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.stopErr, innerW-2)))
	}
	return styleModalDanger.Width(boxW).Render(strings.Join(lines, "\n"))
}
