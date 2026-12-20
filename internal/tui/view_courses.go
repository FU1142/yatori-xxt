package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func (m *appModel) filteredCourses() []aggregation.Course {
	q := strings.ToLower(strings.TrimSpace(m.courseFilterIn.Value()))
	if q == "" {
		return m.courses
	}
	out := make([]aggregation.Course, 0, len(m.courses))
	for _, c := range m.courses {
		if strings.Contains(strings.ToLower(c.CourseName), q) ||
			strings.Contains(strings.ToLower(c.CourseTeacher), q) {
			out = append(out, c)
		}
	}
	return out
}

func (m *appModel) updateCourseFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.courseFilterMode = false
		m.courseFilterIn.Blur()
		m.courseCursor = 0
		return m, nil
	case "esc":
		m.courseFilterMode = false
		m.courseFilterIn.SetValue("")
		m.courseFilterIn.Blur()
		m.courseCursor = 0
		return m, nil
	}
	var cmd tea.Cmd
	m.courseFilterIn, cmd = m.courseFilterIn.Update(msg)
	m.courseCursor = 0
	return m, cmd
}

func (m *appModel) updateCourses(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	acc, ok := m.activeAccount()
	if !ok {
		switch msg.String() {
		case "enter", "a", " ":
			return m, m.switchTab(tabAccounts)
		case "left":
			return m, m.switchTab(tabAccounts)
		case "right":
			return m, m.switchTab(tabTasks)
		}
		return m, nil
	}

	if m.coursesLoading {
		switch msg.String() {
		case "left":
			return m, m.switchTab(tabAccounts)
		case "right":
			return m, m.switchTab(tabTasks)
		}
		return m, nil
	}

	list := m.filteredCourses()
	if m.courseCursor >= len(list) {
		m.courseCursor = max(0, len(list)-1)
	}

	switch msg.String() {
	case "left", "h":
		return m, m.switchTab(tabAccounts)
	case "right", "l":
		return m, m.switchTab(tabTasks)
	case "up", "k":
		if m.courseCursor > 0 {
			m.courseCursor--
		}
	case "down", "j":
		if m.courseCursor < len(list)-1 {
			m.courseCursor++
		}
	case "g":
		m.courseCursor = 0
	case "G":
		if len(list) > 0 {
			m.courseCursor = len(list) - 1
		}
	case " ":
		if len(list) > 0 {
			key := list[m.courseCursor].Key
			if key != "" {
				if m.courseSelected[key] {
					delete(m.courseSelected, key)
				} else {
					m.courseSelected[key] = true
				}
			}
		}
	case "a":
		if len(list) > 0 {
			allSelected := true
			for _, c := range list {
				if c.Key != "" && !m.courseSelected[c.Key] {
					allSelected = false
					break
				}
			}
			if allSelected {
				for _, c := range list {
					delete(m.courseSelected, c.Key)
				}
			} else {
				for _, c := range list {
					if c.Key != "" {
						m.courseSelected[c.Key] = true
					}
				}
			}
		}
	case "/":
		m.courseFilterMode = true
		m.courseFilterIn.Focus()
		return m, textinput.Blink
	case "r":
		return m, m.loadCoursesCmd(acc, true)
	case "enter", "i":
		if len(list) == 0 {
			return m, nil
		}
		target := list[m.courseCursor]
		return m, m.openCourseDetailModal(acc, target)
	case "s":
		if len(list) == 0 {
			return m, nil
		}
		return m, m.openStartTaskModal(list)
	}
	return m, nil
}

func (m *appModel) loadCoursesCmd(acc model.AccountPO, invalidate bool) tea.Cmd {
	m.coursesLoading = true
	m.coursesErr = ""
	return func() tea.Msg {
		if invalidate {
			m.client.courseService.InvalidateCourseCatalog(acc.ID)
		}
		user := accountToConfig(acc)
		list, err := m.client.courseService.PullCoursesContext(m.ctx, acc.ID, user)
		if err != nil {
			return coursesLoadedMsg{accountID: acc.ID, err: localRemoteError(err)}
		}
		proc := m.client.taskManager.ProcessingCourses(acc.ID)
		return coursesLoadedMsg{
			accountID:  acc.ID,
			courses:    list,
			processing: proc,
		}
	}
}

func (m *appModel) renderCoursesView() string {
	h := m.contentHeight()
	if _, ok := m.activeAccount(); !ok {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"请先登录学习通账号",
			"切换到账号页完成登录后即可浏览课程",
			m.width-6,
			h-4,
		))
	}

	if m.coursesLoading {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			m.spinner.View()+" 正在同步课程列表",
			"正在从学习通拉取当前账号的课程数据",
			m.width-6,
			h-4,
		))
	}

	if m.coursesErr != "" && len(m.courses) == 0 {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"课程列表加载失败",
			m.coursesErr,
			m.width-6,
			h-4,
		))
	}

	if len(m.courses) == 0 {
		panel := stylePanelFocused.Width(m.width - 2).Height(h - 2)
		return panel.Render(renderEmptyState(
			"暂无课程",
			"可刷新课程列表重试",
			m.width-6,
			h-4,
		))
	}

	list := m.filteredCourses()
	if m.courseCursor >= len(list) {
		m.courseCursor = max(0, len(list)-1)
	}

	innerW := max(24, m.width-4)
	selectedCount := len(m.courseSelected)

	titleText := fmt.Sprintf("我的课程 (%d)", len(list))
	if strings.TrimSpace(m.courseFilterIn.Value()) != "" {
		titleText = fmt.Sprintf("我的课程 (%d / %d)", len(list), len(m.courses))
	}
	title := stylePanelTitle.Render(titleText)

	var rightMeta []string
	if selectedCount > 0 {
		rightMeta = append(rightMeta, styleBadgePrimary.Render(fmt.Sprintf("已勾选 %d 门", selectedCount)))
	}
	if m.courseFilterMode {
		rightMeta = append(rightMeta, styleAccent.Render("/ "+m.courseFilterIn.View()))
	} else if q := strings.TrimSpace(m.courseFilterIn.Value()); q != "" {
		rightMeta = append(rightMeta, styleBadgeInfo.Render("筛选 "+truncateDisplay(q, 16)))
	}
	rightStr := strings.Join(rightMeta, " ")
	gap := max(1, innerW-lipgloss.Width(title)-lipgloss.Width(rightStr))
	header := title + strings.Repeat(" ", gap) + rightStr

	var lines []string
	lines = append(lines, header, styleHeaderRule.Render(strings.Repeat("─", innerW)))

	if len(list) == 0 {
		lines = append(lines, "", styleMuted.Render("  没有匹配筛选条件的课程"))
	} else {
		maxRows := max(1, h-5)
		if m.courseCursor < m.courseScroll {
			m.courseScroll = m.courseCursor
		}
		if m.courseCursor >= m.courseScroll+maxRows {
			m.courseScroll = m.courseCursor - maxRows + 1
		}
		if m.courseScroll < 0 {
			m.courseScroll = 0
		}
		end := min(len(list), m.courseScroll+maxRows)

		barW := 12
		if innerW < 72 {
			barW = 6
		}

		for i := m.courseScroll; i < end; i++ {
			c := list[i]
			selected := i == m.courseCursor
			checked := m.courseSelected[c.Key]

			box := styleCheckboxOff.Render("[ ]")
			if checked {
				box = styleCheckboxOn.Render("[x]")
			}

			stateBadge := ""
			if m.coursesProc[c.Key] != "" {
				stateBadge = styleBadgeInfo.Render("处理中")
			}

			progressStr := fmt.Sprintf("%3d/%-3d", c.JobFinishCount, c.JobCount)
			bar := renderProgressBar(c.JobFinishCount, c.JobCount, barW)
			rightBlock := bar + " " + styleMuted.Render(progressStr)
			if stateBadge != "" {
				rightBlock = stateBadge + " " + rightBlock
			}
			rightW := lipgloss.Width(rightBlock)

			leftAvail := max(14, innerW-2-4-rightW-2)
			teacherW := 0
			if innerW >= 78 {
				teacherW = min(14, leftAvail/3)
			}
			nameW := leftAvail - teacherW
			if teacherW > 0 {
				nameW -= 2
			}

			namePart := truncateDisplay(c.CourseName, max(8, nameW))
			nameStyled := styleTextStrong.Render(padRight(namePart, max(8, nameW)))
			if selected {
				nameStyled = styleAccent.Render(padRight(namePart, max(8, nameW)))
			}
			leftText := box + " " + nameStyled
			if teacherW > 0 {
				teacherPart := truncateDisplay(c.CourseTeacher, teacherW)
				leftText += "  " + styleMuted.Render(padRight(teacherPart, teacherW))
			}

			rowGap := max(1, innerW-2-lipgloss.Width(leftText)-rightW)
			rowContent := leftText + strings.Repeat(" ", rowGap) + rightBlock
			lines = append(lines, renderRow(selected, true, innerW, rowContent))
		}
	}

	return stylePanelFocused.Width(m.width - 2).Height(h - 2).Render(strings.Join(lines, "\n"))
}

func (m *appModel) openCourseDetailModal(acc model.AccountPO, target aggregation.Course) tea.Cmd {
	m.modal = modalCourseDetail
	m.detailLoading = true
	m.detailCourseID = target.Key
	m.detailData = nil
	m.detailErr = ""
	m.resizeComponents()

	return func() tea.Msg {
		m.client.courseService.InvalidateCourseDetails(acc.ID, target.Key)
		d, err := m.client.courseService.PullCourseDetailContext(m.ctx, acc.ID, accountToConfig(acc), target.Key)
		if err != nil {
			return courseDetailLoadedMsg{courseID: target.Key, err: localRemoteError(err)}
		}
		return courseDetailLoadedMsg{courseID: target.Key, detail: d}
	}
}

func (m *appModel) updateCourseDetailModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
		return m, nil
	case "s":
		if m.detailData != nil {
			c := m.detailData.Course
			return m, m.openStartTaskForCourses([]aggregation.Course{c})
		}
		return m, nil
	case "g":
		m.detailViewport.GotoTop()
		return m, nil
	case "G":
		m.detailViewport.GotoBottom()
		return m, nil
	}
	var cmd tea.Cmd
	m.detailViewport, cmd = m.detailViewport.Update(msg)
	return m, cmd
}

func (m *appModel) renderCourseDetailModal() string {
	modalW := min(max(56, m.width-12), 96)
	innerW := modalW - 6

	title := "课程详情"
	if m.detailData != nil {
		title = "课程详情 " + truncateDisplay(m.detailData.Course.CourseName, innerW-10)
	}

	var lines []string
	lines = append(lines, stylePanelTitle.Render(title), styleHeaderRule.Render(strings.Repeat("─", innerW)))

	if m.detailLoading {
		lines = append(lines, "", m.spinner.View()+" "+styleText.Render("正在加载课程章节与任务点"), "")
	} else if m.detailErr != "" {
		lines = append(lines, "", styleDanger.Render(m.detailErr), "")
	} else if m.detailData != nil {
		lines = append(lines, m.detailViewport.View())
	}

	return styleModalBox.Width(modalW).Render(strings.Join(lines, "\n"))
}

func (m *appModel) renderCourseDetailBody(d *course.Detail) string {
	w := m.detailViewport.Width
	var lines []string

	summary := strings.Join([]string{
		styleBadgePrimary.Render(fmt.Sprintf("章节 %d", len(d.Chapters.Knowledge))),
		styleBadgeInfo.Render(fmt.Sprintf("任务点 %d", len(d.TaskPoints))),
		styleBadgeWarn.Render(fmt.Sprintf("作业 %d", len(d.Works))),
		styleBadgeDanger.Render(fmt.Sprintf("考试 %d", len(d.Exams))),
		styleBadgeMuted.Render(fmt.Sprintf("资料 %d", len(d.Documents))),
	}, " ")
	lines = append(lines, summary, "")

	if len(d.PartialReasons) > 0 {
		for _, reason := range d.PartialReasons {
			lines = append(lines, styleWarning.Render(truncateDisplay(reason, w-2)))
		}
		lines = append(lines, "")
	}

	if len(d.Chapters.Knowledge) > 0 {
		lines = append(lines, styleSectionTitle.Render("章节进度"))
		for _, ch := range d.Chapters.Knowledge {
			bar := renderProgressBar(ch.PointFinished, ch.PointTotal, 10)
			label := strings.TrimSpace(clean(ch.Label) + " " + clean(ch.Name))
			stat := fmt.Sprintf("%d/%d", ch.PointFinished, ch.PointTotal)
			left := truncateDisplay(label, max(12, w-20))
			lines = append(lines, fmt.Sprintf("  %s  %s %s", padRight(left, max(12, w-20)), bar, styleMuted.Render(stat)))
		}
		lines = append(lines, "")
	}

	if len(d.TaskPoints) > 0 {
		lines = append(lines, styleSectionTitle.Render("任务点"))
		for _, p := range d.TaskPoints {
			mark := styleMuted.Render("[ ]")
			if p.Completed != nil && *p.Completed {
				mark = styleSuccess.Render("[x]")
			}
			lines = append(lines, "  "+mark+" "+truncateDisplay(p.Title, w-8))
		}
		lines = append(lines, "")
	}

	if len(d.Works) > 0 {
		lines = append(lines, styleSectionTitle.Render("作业"))
		for _, wk := range d.Works {
			lines = append(lines, "  "+styleWarning.Render("-")+" "+truncateDisplay(wk.Name, w-6))
		}
		lines = append(lines, "")
	}

	if len(d.Exams) > 0 {
		lines = append(lines, styleSectionTitle.Render("考试"))
		for _, ex := range d.Exams {
			lines = append(lines, "  "+styleDanger.Render("-")+" "+truncateDisplay(ex.Name, w-6))
		}
		lines = append(lines, "")
	}

	if len(d.Documents) > 0 {
		lines = append(lines, styleSectionTitle.Render("资料"))
		for _, doc := range d.Documents {
			lines = append(lines, "  "+styleMuted.Render("-")+" "+truncateDisplay(doc.Name, w-6))
		}
	}

	return strings.Join(lines, "\n")
}

func (m *appModel) openStartTaskModal(visible []aggregation.Course) tea.Cmd {
	var picked []aggregation.Course
	seen := make(map[string]bool)
	for _, c := range m.courses {
		if c.Key != "" && m.courseSelected[c.Key] && !seen[c.Key] {
			seen[c.Key] = true
			picked = append(picked, c)
		}
	}
	if len(picked) == 0 && len(visible) > 0 {
		cur := visible[m.courseCursor]
		if cur.Key != "" {
			picked = append(picked, cur)
		}
	}
	if len(picked) == 0 {
		return m.setToast(toastError, "请先选择有效课程")
	}
	return m.openStartTaskForCourses(picked)
}

func (m *appModel) openStartTaskForCourses(picked []aggregation.Course) tea.Cmd {
	ids := make([]string, 0, len(picked))
	names := make([]string, 0, len(picked))
	for _, c := range picked {
		if c.Key == "" {
			continue
		}
		ids = append(ids, c.Key)
		names = append(names, clean(c.CourseName))
	}
	if len(ids) == 0 {
		return m.setToast(toastError, "所选课程标识为空")
	}
	m.modal = modalStartTask
	m.startCourseIDs = ids
	m.startCourseNames = names
	m.startKindIdx = 0
	m.startWorkerCount = m.client.configStore.Current().Task.EffectiveWorkerCount()
	m.startConfirmStep = false
	m.startConfirmBtn = 0
	m.startBusy = false
	m.startErr = ""
	return nil
}

func (m *appModel) updateStartTaskModal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		if m.startConfirmStep && !m.startBusy {
			m.startConfirmStep = false
			m.startErr = ""
			return m, nil
		}
		m.modal = modalNone
		return m, nil
	}
	if m.startBusy {
		return m, nil
	}

	if m.startConfirmStep {
		switch msg.String() {
		case "-", "_":
			if m.startWorkerCount > 1 {
				m.startWorkerCount--
			}
			return m, nil
		case "+", "=":
			m.startWorkerCount++
			return m, nil
		case "left", "h":
			if m.startConfirmBtn == 1 {
				m.startConfirmBtn = 0
			} else if m.startWorkerCount > 1 {
				m.startWorkerCount--
			}
			return m, nil
		case "right", "l":
			if m.startConfirmBtn == 0 {
				m.startWorkerCount++
			}
			return m, nil
		case "tab":
			m.startConfirmBtn = 1 - m.startConfirmBtn
			return m, nil
		case "y", "Y":
			return m.submitStartTask()
		case "enter", " ":
			if m.startConfirmBtn == 1 {
				m.startConfirmStep = false
				return m, nil
			}
			return m.submitStartTask()
		case "n", "N":
			m.startConfirmStep = false
			return m, nil
		}
		return m, nil
	}

	switch msg.String() {
	case "up", "k", "left":
		if m.startKindIdx > 0 {
			m.startKindIdx--
		}
	case "down", "j", "right":
		if m.startKindIdx < len(kinds)-1 {
			m.startKindIdx++
		}
	case "1":
		m.startKindIdx = 0
	case "2":
		m.startKindIdx = 1
	case "3":
		m.startKindIdx = 2
	case "enter", " ":
		m.startConfirmStep = true
		m.startConfirmBtn = 0
		m.startErr = ""
	}
	return m, nil
}

func (m *appModel) submitStartTask() (tea.Model, tea.Cmd) {
	acc, ok := m.activeAccount()
	if !ok {
		m.startErr = "当前未登录账号"
		return m, nil
	}
	m.startBusy = true
	m.startErr = ""
	ids := append([]string(nil), m.startCourseIDs...)
	kind := kinds[m.startKindIdx]
	workerCount := m.startWorkerCount
	title := strings.Join(m.startCourseNames, "、")
	return m, func() tea.Msg {
		err := m.client.createTask(acc, ids, kind, workerCount)
		return taskCreatedMsg{title: title, kind: kind, err: err}
	}
}

func (m *appModel) renderStartTaskModal() string {
	boxW := min(max(50, m.width-16), 66)
	innerW := boxW - 6

	courseSummary := strings.Join(m.startCourseNames, "、")
	kindOptions := []struct {
		title string
		desc  string
	}{
		{"任务点", "自动完成视频、音频、文档及章节测验"},
		{"作业", "自动拉取并作答所选课程的待完成作业"},
		{"考试", "自动拉取并作答所选课程的待完成考试"},
	}

	var lines []string
	lines = append(lines,
		stylePanelTitle.Render(fmt.Sprintf("启动课程任务（已选 %d 门）", len(m.startCourseIDs))),
		styleHeaderRule.Render(strings.Repeat("─", innerW)),
		"",
		styleMuted.Render("目标课程：")+styleTextStrong.Render(truncateDisplay(courseSummary, innerW-10)),
		"",
	)

	if !m.startConfirmStep {
		lines = append(lines, styleMuted.Render("选择任务类型："), "")
		for i, opt := range kindOptions {
			selected := i == m.startKindIdx
			mark := styleSubtle.Render("( )")
			titleStyled := styleTextStrong.Render(opt.title)
			if selected {
				mark = styleAccent.Render("(*)")
				titleStyled = styleAccent.Render(opt.title)
			}
			row := mark + " " + titleStyled + "  " + styleMuted.Render(truncateDisplay(opt.desc, innerW-16))
			lines = append(lines, renderRow(selected, true, innerW, row))
		}
	} else {
		chosenKind := labels[kinds[m.startKindIdx]]
		stepper := styleKeyCap.Render("-") + " " + styleTextStrong.Render(fmt.Sprintf(" %d ", m.startWorkerCount)) + " " + styleKeyCap.Render("+")

		confirmBtn := styleBtnActive.Render(" 确认启动 ")
		backBtn := styleBtnInactive.Render(" 返回重选 ")
		if m.startConfirmBtn == 1 {
			confirmBtn = styleBtnInactive.Render(" 确认启动 ")
			backBtn = styleBtnActive.Render(" 返回重选 ")
		}

		lines = append(lines,
			styleWarning.Render(fmt.Sprintf("确认启动 %s 的 %s 任务？", truncateDisplay(courseSummary, innerW-20), chosenKind)),
			"",
			styleMuted.Render("并发协程数  ")+stepper,
			"",
			"  "+confirmBtn+"   "+backBtn,
		)
	}

	if m.startBusy {
		lines = append(lines, "", m.spinner.View()+" "+styleAccent.Render("正在创建并启动任务"))
	}
	if m.startErr != "" {
		lines = append(lines, "", styleDanger.Render(truncateDisplay(m.startErr, innerW-2)))
	}

	return styleModalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}
