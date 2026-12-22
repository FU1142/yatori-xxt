package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/tree"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type paneFocus int

const (
	focusMode paneFocus = iota
	focusCourses
	focusDetail
)

type assessmentStat struct {
	workDone, workTotal int
	examDone, examTotal int
}

type coursesPane struct {
	courses, visible                                 []aggregation.Course
	cursor                                           int
	selected                                         map[string]bool
	filter                                           textinput.Model
	searching, loading                               bool
	focus                                            paneFocus
	catalogError, detailError                        string
	generation                                       int
	cancel                                           context.CancelFunc
	prefetchGen                                      int
	prefetchCancel                                   context.CancelFunc
	courseStats                                      map[string]assessmentStat
	detail                                           *course.Detail
	row                                              int
	rows                                             []contentRow
	items                                            map[string]bool
	mode                                             int
	startIDs, startNames, startItems, startItemNames []string
	startTargeted                                    bool
	startDirectSubmit                                bool
}

type catalogMsg struct {
	gen  int
	data course.CatalogResult
	err  error
}
type detailDue int
type detailMsg struct {
	gen  int
	data *course.Detail
	err  error
}
type prefetchMsg struct {
	gen  int
	key  string
	stat assessmentStat
	next int
}

func (m *appModel) stopPrefetch() {
	if m.prefetchCancel != nil {
		m.prefetchCancel()
		m.prefetchCancel = nil
	}
	m.prefetchGen++
}

func (m *appModel) stopRequests() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.generation++
}

func (m *appModel) resetCourses() {
	mode := m.mode
	m.stopRequests()
	m.stopPrefetch()
	m.coursesPane = coursesPane{
		generation:  m.generation,
		prefetchGen: m.prefetchGen,
		mode:        mode,
		focus:       focusCourses,
		selected:    map[string]bool{},
		courseStats: map[string]assessmentStat{},
		filter:      newInput("课程或教师", 80, m.searchWidth(), false),
	}
}

func (m *appModel) request(fn func(context.Context) tea.Msg) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	result := make(chan tea.Msg, 1)
	m.workers.Go(func() { defer cancel(); result <- fn(ctx) })
	return func() tea.Msg { return <-result }
}

func (m *appModel) loadCatalog(refresh bool) tea.Cmd {
	a, ok := m.activeAccount()
	if !ok {
		return nil
	}
	m.resetCourses()
	if refresh {
		m.client.courseService.Invalidate(a.ID)
	}
	m.loading = true
	gen := m.generation
	return m.request(func(ctx context.Context) tea.Msg {
		data, err := m.client.courseService.Catalog(ctx, a.ID)
		return catalogMsg{gen, data, err}
	})
}

func (m *appModel) selectCourse() tea.Cmd {
	m.stopRequests()
	if m.focus == focusDetail {
		m.focus = focusCourses
	}
	m.detail, m.detailError, m.rows = nil, "", nil
	m.row = 0
	m.items = map[string]bool{}
	if len(m.visible) == 0 {
		return nil
	}
	gen := m.generation
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return detailDue(gen) })
}

func (m *appModel) courseMessage(msg tea.Msg) tea.Cmd {
	switch v := msg.(type) {
	case catalogMsg:
		if v.gen != m.generation {
			return nil
		}
		m.loading = false
		if v.err != nil {
			m.catalogError = userFacingRemoteError(v.err)
			return nil
		}
		m.courses = v.data.Courses
		cmd := m.applyFilter()
		if m.mode != 0 {
			return tea.Batch(cmd, m.startPrefetch())
		}
		return cmd
	case detailDue:
		if int(v) != m.generation || len(m.visible) == 0 {
			return nil
		}
		a, ok := m.activeAccount()
		if !ok {
			return nil
		}
		c := m.visible[m.cursor]
		return m.request(func(ctx context.Context) tea.Msg {
			data, err := m.client.courseService.Detail(ctx, a.ID, c)
			return detailMsg{int(v), data, err}
		})
	case detailMsg:
		if v.gen != m.generation {
			return nil
		}
		if v.err != nil {
			m.detailError = userFacingRemoteError(v.err)
			return nil
		}
		if v.data == nil || len(m.visible) == 0 || v.data.Course.Key != m.visible[m.cursor].Key {
			m.detailError = "课程详情与选择不符"
			return nil
		}
		m.detail = v.data
		m.rows = contentRows(v.data)
		m.recordCourseStat(v.data)
	case prefetchMsg:
		if v.gen != m.prefetchGen {
			return nil
		}
		if v.key != "" {
			if m.courseStats == nil {
				m.courseStats = map[string]assessmentStat{}
			}
			m.courseStats[v.key] = v.stat
		}
		return m.prefetchNext(v.gen, v.next)
	}
	return nil
}

func (m *appModel) recordCourseStat(d *course.Detail) {
	if d == nil || d.Course.Key == "" {
		return
	}
	if m.courseStats == nil {
		m.courseStats = map[string]assessmentStat{}
	}
	workDone, workTotal := assessmentCompletion(d, 1)
	examDone, examTotal := assessmentCompletion(d, 2)
	m.courseStats[d.Course.Key] = assessmentStat{
		workDone:  workDone,
		workTotal: workTotal,
		examDone:  examDone,
		examTotal: examTotal,
	}
}

func (m *appModel) startPrefetch() tea.Cmd {
	if m.mode == 0 || len(m.courses) == 0 {
		return nil
	}
	m.stopPrefetch()
	return m.prefetchNext(m.prefetchGen, 0)
}

func (m *appModel) prefetchNext(gen, start int) tea.Cmd {
	if gen != m.prefetchGen || m.mode == 0 {
		return nil
	}
	a, ok := m.activeAccount()
	if !ok {
		return nil
	}
	for i := start; i < len(m.courses); i++ {
		c := m.courses[i]
		if c.Key == "" || c.State == 1 || !c.IsStart {
			continue
		}
		if _, exists := m.courseStats[c.Key]; exists {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		m.prefetchCancel = cancel
		result := make(chan tea.Msg, 1)
		m.workers.Go(func() {
			defer cancel()
			d, err := m.client.courseService.Detail(ctx, a.ID, c)
			if err != nil || d == nil {
				result <- prefetchMsg{gen: gen, next: i + 1}
				return
			}
			workDone, workTotal := assessmentCompletion(d, 1)
			examDone, examTotal := assessmentCompletion(d, 2)
			result <- prefetchMsg{
				gen: gen,
				key: c.Key,
				stat: assessmentStat{
					workDone:  workDone,
					workTotal: workTotal,
					examDone:  examDone,
					examTotal: examTotal,
				},
				next: i + 1,
			}
		})
		return func() tea.Msg { return <-result }
	}
	return nil
}

func (m *appModel) applyFilter() tea.Cmd {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	m.visible = nil
	for _, c := range m.courses {
		if strings.Contains(strings.ToLower(c.CourseName+" "+c.CourseTeacher), q) {
			m.visible = append(m.visible, c)
		}
	}
	m.cursor = 0
	return m.selectCourse()
}

func (m *appModel) updateFilter(msg tea.Msg) tea.Cmd {
	before := m.filter.Value()
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if before != m.filter.Value() && !m.loading {
		return tea.Batch(cmd, m.applyFilter())
	}
	return cmd
}

func (m *appModel) setMode(mode int) tea.Cmd {
	if mode < 0 || mode >= len(kinds) || mode == m.mode {
		return nil
	}
	m.mode = mode
	clear(m.selected)
	clear(m.items)
	m.row = 0
	if m.mode == 0 {
		if m.focus == focusDetail {
			m.focus = focusCourses
		}
		m.stopPrefetch()
		return nil
	}
	return m.startPrefetch()
}

func (m *appModel) visibleRows() []contentRow {
	if m.mode == 0 {
		return m.rows
	}
	filtered := make([]contentRow, 0, len(m.rows))
	for _, r := range m.rows {
		if r.kind == m.mode {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

func (m *appModel) updateCourses(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if m.searching {
		if key != "enter" && key != "esc" {
			return m.updateFilter(msg)
		}
		m.searching = false
		m.filter.Blur()
		if key == "esc" && !m.loading {
			m.filter.Reset()
			return m.applyFilter()
		}
		return nil
	}
	switch key {
	case "tab":
		return m.setMode((m.mode + 1) % len(kinds))
	case "a":
		m.modal = modalAccounts
		for i, a := range m.accounts {
			if a.ID == m.client.settings.ActiveID {
				m.accountCursor = i
			}
		}
	case "s":
		return m.openSettings()
	case "r":
		return m.loadCatalog(true)
	default:
		switch m.focus {
		case focusMode:
			switch key {
			case "right", "enter", "esc":
				m.focus = focusCourses
			case "/":
				m.focus = focusCourses
				m.searching = true
				return m.filter.Focus()
			default:
				return m.setMode(move(m.mode, len(kinds), key))
			}
		case focusDetail:
			if key == "enter" {
				return m.openStart()
			}
			return m.updateContent(key)
		default:
			switch key {
			case "enter":
				if m.mode != 0 {
					if len(m.visible) > 0 {
						m.focus = focusDetail
						rows := m.visibleRows()
						if len(rows) == 0 {
							m.row = 0
						} else {
							m.row = min(m.row, len(rows)-1)
						}
					}
					return nil
				}
				return m.openStart()
			case "/":
				m.searching = true
				return m.filter.Focus()
			case "esc":
				clear(m.selected)
				if m.filter.Value() != "" && !m.loading {
					m.filter.Reset()
					return m.applyFilter()
				}
			case "left":
				m.focus = focusMode
			case "right":
				if len(m.visible) > 0 && m.mode != 0 {
					m.focus = focusDetail
					rows := m.visibleRows()
					if len(rows) == 0 {
						m.row = 0
					} else {
						m.row = min(m.row, len(rows)-1)
					}
				}
			case " ":
				if m.mode == 0 && len(m.visible) > 0 {
					id := m.visible[m.cursor].Key
					if id == "" {
						m.notice = "课程标识为空"
						return nil
					}
					if m.selected[id] {
						delete(m.selected, id)
					} else {
						m.selected[id] = true
					}
				}
			default:
				pos := move(m.cursor, len(m.visible), key)
				if pos != m.cursor {
					m.cursor = pos
					return m.selectCourse()
				}
			}
		}
	}
	return nil
}

type contentRow struct {
	title, status, id string
	deadline          string
	kind              int
}

func assessmentDeadline(endAt int64, failed, hide bool) string {
	if hide {
		return ""
	}
	if endAt > 0 {
		return "截止时间：" + time.UnixMilli(endAt).Format("2006年01月02日")
	}
	if failed {
		return "截止时间：加载失败"
	}
	return "截止时间：未知"
}

func contentRows(d *course.Detail) []contentRow {
	rows := make([]contentRow, 0, len(d.Works)+len(d.Exams))
	for _, w := range d.Works {
		status := course.WorkDisplayStatus(w)
		row := contentRow{title: w.Name, status: status, kind: 1,
			deadline: assessmentDeadline(w.EndAt, w.DeadlineFailed, aggregation.IsCompletedWorkStatus(status) || status == "已截止")}
		if course.WorkRunnable(w) {
			row.id = course.WorkID(d.Course.Key, w)
		}
		rows = append(rows, row)
	}
	for _, e := range d.Exams {
		row := contentRow{title: e.Name, status: e.Status, kind: 2,
			deadline: assessmentDeadline(e.EndAt, e.DeadlineFailed, aggregation.IsCompletedExamStatus(e.Status) || e.Status == "已截止")}
		if course.ExamRunnable(e) {
			row.id = course.ExamID(d.Course.Key, e)
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *appModel) updateContent(key string) tea.Cmd {
	rows := m.visibleRows()
	switch key {
	case "esc", "left":
		m.focus = focusCourses
		clear(m.items)
	case " ":
		if len(rows) == 0 {
			return nil
		}
		m.row = min(m.row, len(rows)-1)
		r := rows[m.row]
		switch {
		case r.id == "":
			m.notice = "此项不可执行"
		case m.items[r.id]:
			delete(m.items, r.id)
		default:
			m.items[r.id] = true
		}
	default:
		if len(rows) == 0 {
			m.row = 0
			return nil
		}
		m.row = move(m.row, len(rows), key)
	}
	return nil
}

func (m *appModel) openStart() tea.Cmd {
	m.startIDs, m.startNames, m.startItems, m.startItemNames = nil, nil, nil, nil
	m.startTargeted = false
	m.startDirectSubmit = false
	if len(m.visible) == 0 {
		m.notice = "请先选择课程"
		return nil
	}
	current := m.visible[m.cursor]
	if m.focus == focusDetail && m.mode != 0 {
		rows := m.visibleRows()
		if len(rows) == 0 {
			m.notice = fmt.Sprintf("暂无可执行%s", labels[kinds[m.mode]])
			return nil
		}
		if len(m.items) > 0 {
			for _, r := range rows {
				if r.id != "" && m.items[r.id] {
					m.startItems = append(m.startItems, r.id)
					m.startItemNames = append(m.startItemNames, r.title)
				}
			}
			slices.Sort(m.startItems)
		} else {
			r := rows[min(m.row, len(rows)-1)]
			if r.id == "" {
				m.notice = "此项不可执行"
				return nil
			}
			m.startItems = []string{r.id}
			m.startItemNames = []string{r.title}
		}
		if len(m.startItems) == 0 {
			m.notice = "请先选择可执行项目"
			return nil
		}
		if current.Key == "" {
			m.notice = "没有有效课程"
			return nil
		}
		m.startTargeted = true
		m.startIDs = []string{current.Key}
		m.startNames = []string{current.CourseName}
		m.modal = modalStart
		return nil
	}
	for _, c := range m.courses {
		pick := m.selected[c.Key]
		if len(m.selected) == 0 {
			pick = c.Key == current.Key
		}
		if pick && c.Key != "" {
			m.startIDs = append(m.startIDs, c.Key)
			m.startNames = append(m.startNames, c.CourseName)
		}
	}
	if len(m.startIDs) == 0 {
		m.notice = "没有有效课程"
		return nil
	}
	if m.mode == 0 && len(m.startIDs) == 1 {
		return m.launchStartBatch()
	}
	m.modal = modalStart
	return nil
}

func (m *appModel) launchStartBatch() tea.Cmd {
	a, ok := m.activeAccount()
	if !ok || len(m.startIDs) == 0 {
		return nil
	}
	u := config.Batch{AccountID: a.ID, Kind: kinds[m.mode], Courses: m.startIDs}
	if m.mode != 0 && m.startDirectSubmit {
		u.EnableDirectSubmission()
	}
	if m.startTargeted {
		if m.detail == nil || len(m.startItems) == 0 || len(m.startIDs) != 1 || m.startIDs[0] != m.detail.Course.Key {
			m.notice = "所选项目已失效"
			return nil
		}
		target := config.TaskTarget{ClassID: m.startIDs[0], ItemIDs: m.startItems}
		if err := course.ValidateTaskTarget(m.detail, u.Kind, target); err != nil {
			m.notice = err.Error()
			return nil
		}
		u.Target = &target
	}
	return m.beginBatch(u)
}

func (m *appModel) updateStart(key string) tea.Cmd {
	switch key {
	case "esc":
		m.modal = modalNone
		return nil
	case "enter":
		return m.launchStartBatch()
	}
	if m.mode != 0 {
		switch key {
		case "up", "left":
			m.startDirectSubmit = false
		case "down", "right":
			m.startDirectSubmit = true
		case "tab", " ":
			m.startDirectSubmit = !m.startDirectSubmit
		}
	}
	return nil
}

func (m *appModel) startView() (string, []string) {
	w := min(56, m.width-4)
	inner := w - 4
	kindLabel := labels[kinds[m.mode]]
	var title, summary string
	if m.mode == 0 {
		title = fmt.Sprintf("章节任务点  %d 门", len(m.startIDs))
		summary = strings.Join(m.startNames, "、")
	} else {
		title = fmt.Sprintf("%s  %d 项", kindLabel, len(m.startItems))
		summary = strings.Join(m.startNames, "、")
		if len(m.startItemNames) > 0 {
			summary += " / " + strings.Join(m.startItemNames, "、")
		}
	}
	lines := []string{
		stylePanelTitle.Render(truncateDisplay(title, inner)),
		styleTextStrong.Render(truncateDisplay(summary, inner)),
	}
	hints := []string{
		keyHint("Enter", "开始"),
		keyHint("Esc", "返回"),
	}
	if m.mode != 0 {
		if m.contentHeight() >= 10 {
			lines = append(lines, "")
		}
		saveMark, submitMark := "● ", "○ "
		if m.startDirectSubmit {
			saveMark, submitMark = "○ ", "● "
		}
		lines = append(lines,
			renderRow(!m.startDirectSubmit, []styledSpan{
				{text: saveMark, fg: colorSuccess, bold: !m.startDirectSubmit},
				{text: truncateDisplay("仅保存答案", max(4, inner-2)), plain: true},
			}, nil, inner),
			renderRow(m.startDirectSubmit, []styledSpan{
				{text: submitMark, fg: colorWarning, bold: m.startDirectSubmit},
				{text: truncateDisplay("直接提交", max(4, inner-2)), plain: true},
			}, nil, inner),
		)
		hints = []string{
			keyHint("↑↓", "提交方式"),
			keyHint("Enter", "开始"),
			keyHint("Esc", "返回"),
		}
	}
	return stylePanelFocused.Width(w - 2).Render(strings.Join(lines, "\n")), hints
}

func (m *appModel) modePanel(w, h int) string {
	titleStyle := stylePanelTitleDim
	if m.focus == focusMode {
		titleStyle = stylePanelTitle
	}
	inner := max(4, w-4)
	lines := []string{
		titleStyle.Render("模式"),
		styleHeaderRule.Render(strings.Repeat("─", inner)),
	}
	names := []string{"章节任务点", "作业", "考试"}
	if inner < 12 {
		names = []string{"任务点", "作业", "考试"}
	}
	for i, name := range names {
		active := i == m.mode
		selected := m.focus == focusMode && active
		mark, fg := "  ", colorMuted
		if active {
			mark, fg = "● ", colorPrimary
		}
		textFg := colorMuted
		if active {
			textFg = colorTextStrong
		}
		spans := []styledSpan{
			{text: mark, fg: fg, bold: active},
			{text: truncateDisplay(name, max(2, inner-2)), fg: textFg, bold: active, plain: selected},
		}
		lines = append(lines, renderRow(selected, spans, nil, inner))
	}
	return panel(lines, m.focus == focusMode, w, h)
}

func (m *appModel) enterActionLabel() string {
	if m.mode == 0 {
		if len(m.selected) > 1 {
			return fmt.Sprintf("开始(%d门)", len(m.selected))
		}
		return "开始"
	}
	if m.focus == focusDetail {
		if len(m.items) > 0 {
			return fmt.Sprintf("开始(%d项)", len(m.items))
		}
		return "开始"
	}
	return labels[kinds[m.mode]]
}

func (m *appModel) courseView() (string, []string) {
	var hints []string
	switch {
	case m.searching:
		hints = []string{
			keyHint("Enter", "确认"),
			keyHint("Esc", "清空"),
		}
	case m.focus == focusMode:
		hints = []string{
			keyHint("↑↓", "模式"),
			keyHint("→", "课程"),
			keyHint("a", "账号"),
			keyHint("s", "设置"),
			keyHint("r", "刷新"),
		}
	case m.focus == focusDetail:
		hints = []string{
			keyHint("↑↓", "移动"),
			keyHint("←", "课程"),
			keyHint("Space", "选择"),
			keyHint("Enter", m.enterActionLabel()),
		}
	case m.mode == 0:
		hints = []string{
			keyHint("↑↓", "移动"),
			keyHint("←", "模式"),
			keyHint("Space", "多选"),
			keyHint("Enter", m.enterActionLabel()),
			keyHint("a", "账号"),
			keyHint("s", "设置"),
			keyHint("r", "刷新"),
			keyHint("/", "搜索"),
		}
	default:
		hints = []string{
			keyHint("↑↓", "移动"),
			keyHint("←→", "切换栏"),
			keyHint("Enter", m.enterActionLabel()),
			keyHint("a", "账号"),
			keyHint("s", "设置"),
			keyHint("r", "刷新"),
			keyHint("/", "搜索"),
		}
	}
	h := m.contentHeight()
	w := m.width
	if w < 72 {
		switch m.focus {
		case focusMode:
			return m.modePanel(w, h), hints
		case focusDetail:
			return m.detailPanel(w, h), hints
		default:
			return m.listPanel(w, h), hints
		}
	}
	modeW := 16
	rem := w - modeW
	listW := max(24, rem*2/5)
	detailW := rem - listW
	return lipgloss.JoinHorizontal(lipgloss.Top, m.modePanel(modeW, h), m.listPanel(listW, h), m.detailPanel(detailW, h)), hints
}

func (m *appModel) listPanel(w, h int) string {
	titleStyle := stylePanelTitle
	if m.focus != focusCourses {
		titleStyle = stylePanelTitleDim
	}
	header := titleStyle.Render("课程") + " " + styleBadgeMuted.Render(fmt.Sprintf("%d", len(m.visible)))
	if m.mode == 0 && len(m.selected) > 0 {
		header += " " + styleBadgeSuccess.Render(fmt.Sprintf("已选 %d", len(m.selected)))
	}
	lines := []string{header}
	if m.searching || m.filter.Value() != "" {
		lines = append(lines, renderInputView(m.filter, "/ ", m.searching, max(8, w-4)))
	} else {
		lines = append(lines, styleHeaderRule.Render(strings.Repeat("─", max(1, w-4))))
	}
	switch {
	case m.loading:
		lines = append(lines, renderLoading(m.spinner, "正在获取课程", w-4))
	case m.catalogError != "":
		lines = append(lines, styleDanger.Render(truncateDisplay(m.catalogError, w-4)))
	case len(m.visible) == 0:
		lines = append(lines, styleMuted.Render("没有匹配课程"))
	}
	count := max(0, h-4)
	start := windowStart(m.cursor, len(m.visible), count)
	for i := start; i < min(start+count, len(m.visible)); i++ {
		c := m.visible[i]
		var stat string
		statFg := colorSecondary
		statBold := false
		switch {
		case c.State == 1:
			stat, statFg = "已结束", colorMuted
		case !c.IsStart:
			stat, statFg = "未开课", colorWarning
		case m.mode == 0:
			stat = fmt.Sprintf("%d/%d %s", c.JobFinishCount, c.JobCount, formatPercent(c.JobFinishCount, c.JobCount))
			switch {
			case c.JobCount > 0 && c.JobFinishCount >= c.JobCount:
				statFg, statBold = colorSuccess, true
			case c.JobFinishCount == 0:
				statFg = colorMuted
			}
		default:
			if st, ok := m.courseStats[c.Key]; ok {
				done, total := st.workDone, st.workTotal
				if m.mode == 2 {
					done, total = st.examDone, st.examTotal
				}
				stat = fmt.Sprintf("%d/%d %s", done, total, formatPercent(done, total))
				switch {
				case total > 0 && done >= total:
					statFg, statBold = colorSuccess, true
				case done == 0:
					statFg = colorMuted
				}
			} else {
				stat, statFg = "--", colorSubtle
			}
		}
		prefixWidth := 0
		if m.mode == 0 {
			prefixWidth = 4
		}
		statWidth := lipgloss.Width(stat)
		if statWidth > 0 {
			statWidth++
		}
		nameWidth := max(4, w-4-prefixWidth-statWidth)
		nameSpan := styledSpan{text: truncateDisplay(c.CourseName, nameWidth), plain: true}
		if i == m.cursor && m.focus != focusCourses {
			nameSpan = styledSpan{text: truncateDisplay(c.CourseName, nameWidth), fg: colorPrimary, bold: true}
		}
		var left []styledSpan
		if m.mode == 0 {
			markText, markFg, markBold := "[ ] ", colorSubtle, false
			if m.selected[c.Key] {
				markText, markFg, markBold = "[✓] ", colorSuccess, true
			}
			left = append(left, styledSpan{text: markText, fg: markFg, bold: markBold})
		}
		left = append(left, nameSpan)
		var right []styledSpan
		if stat != "" {
			right = []styledSpan{{text: stat, fg: statFg, bold: statBold}}
		}
		lines = append(lines, renderRow(m.focus == focusCourses && i == m.cursor, left, right, w-4))
	}
	return panel(lines, m.focus == focusCourses, w, h)
}

func statusColor(status string) lipgloss.TerminalColor {
	switch {
	case status == "已截止" || status == "已结束":
		return colorMuted
	case aggregation.IsCompletedWorkStatus(status):
		return colorSuccess
	case strings.Contains(status, "待") || strings.Contains(status, "未"):
		return colorWarning
	case strings.Contains(status, "已") || strings.Contains(status, "完成"):
		return colorSuccess
	default:
		return colorMuted
	}
}

func (m *appModel) detailPanel(w, h int) string {
	if len(m.visible) == 0 {
		return panel([]string{stylePanelTitleDim.Render(labels[kinds[m.mode]])}, false, w, h)
	}
	if m.mode == 0 {
		return m.chapterDetailPanel(w, h)
	}
	return m.assessmentDetailPanel(w, h)
}

func (m *appModel) chapterDetailPanel(w, h int) string {
	c := m.visible[m.cursor]
	width := w - 4
	lines := []string{styleTextStrong.Render(truncateDisplay(c.CourseName, width))}
	if h >= 10 {
		lines = append(lines, styleMuted.Render(truncateDisplay(c.CourseTeacher, width)), "")
	}
	stat := fmt.Sprintf("%d/%d %s", c.JobFinishCount, c.JobCount, formatPercent(c.JobFinishCount, c.JobCount))
	progress := styleSecondary
	if c.JobCount > 0 && c.JobFinishCount >= c.JobCount {
		progress = styleSuccess
	}
	lines = append(lines, spread(styleTextStrong.Render(truncateDisplay("章节任务点", width-len(stat)-1)), progress.Render(stat), width))
	lines = append(lines, renderProgressBar(c.JobFinishCount, c.JobCount, min(36, width)))
	if h >= 12 {
		deadline := strings.TrimSpace(c.EndDate)
		if deadline == "" {
			deadline = "未提供"
		}
		lines = append(lines, styleMuted.Render(truncateDisplay("课程截止 "+deadline, width)))
	}
	lines = append(lines, "")
	switch {
	case m.detailError != "":
		lines = append(lines, styleDanger.Render(truncateDisplay(m.detailError, width)))
	case c.State == 1:
		lines = append(lines, styleMuted.Render("课程已结束"))
	case m.detail == nil:
		lines = append(lines, renderLoading(m.spinner, "正在获取章节", width))
	default:
		d := m.detail
		if slices.Contains(d.PartialReasons, "chapters_error") {
			lines = append(lines, styleWarning.Render("章节加载失败"))
			break
		}
		chapters := d.Chapters.Knowledge
		header := stylePanelTitle.Render(fmt.Sprintf("章节 %d", len(chapters)))
		lines = append(lines, header)
		if len(chapters) == 0 {
			lines = append(lines, styleMuted.Render("暂无章节"))
			break
		}
		count := max(0, h-2-len(lines))
		treeLines := renderChapterTree(chapters, width)
		for i := 0; i < len(treeLines) && count > 0; i++ {
			lines = append(lines, treeLines[i])
			count--
		}
	}
	return panel(lines, false, w, h)
}

func renderChapterTree(chapters []aggregation.KnowledgeItem, width int) []string {
	if len(chapters) == 0 || width <= 4 {
		return nil
	}
	byID := make(map[int]int, len(chapters))
	for i, k := range chapters {
		if k.ID != 0 {
			byID[k.ID] = i
		}
	}
	children := make(map[int][]int)
	var roots []int
	for i, k := range chapters {
		if k.ParentNodeID != 0 && k.ParentNodeID != k.ID {
			if _, ok := byID[k.ParentNodeID]; ok {
				children[k.ParentNodeID] = append(children[k.ParentNodeID], i)
				continue
			}
		}
		roots = append(roots, i)
	}
	visited := make(map[int]bool, len(chapters))
	formatNode := func(k aggregation.KnowledgeItem, depth int) string {
		title := strings.TrimSpace(k.Name)
		if label := strings.TrimSpace(k.Label); label != "" && !strings.HasPrefix(title, label) {
			title = label + " " + title
		}
		var stat string
		statWidth := 0
		if k.PointTotal > 0 {
			raw := fmt.Sprintf("%d/%d", k.PointFinished, k.PointTotal)
			st := styleSecondary
			if k.PointFinished >= k.PointTotal {
				st = styleSuccess
			} else if k.PointFinished == 0 {
				st = styleMuted
			}
			stat = "  " + st.Render(raw)
			statWidth = lipgloss.Width(raw) + 2
		}
		prefixWidth := (depth + 1) * 4
		avail := max(4, width-prefixWidth-statWidth)
		return styleText.Render(truncateDisplay(title, avail)) + stat
	}
	var build func(idx, depth int) any
	build = func(idx, depth int) any {
		visited[idx] = true
		k := chapters[idx]
		label := formatNode(k, depth)
		kids := children[k.ID]
		if len(kids) == 0 {
			return label
		}
		node := tree.Root(label)
		for _, childIdx := range kids {
			if !visited[childIdx] {
				node.Child(build(childIdx, depth+1))
			}
		}
		return node
	}
	root := tree.New().
		Enumerator(tree.RoundedEnumerator).
		EnumeratorStyle(styleSubtle)
	for _, idx := range roots {
		if !visited[idx] {
			root.Child(build(idx, 0))
		}
	}
	for i := range chapters {
		if !visited[i] {
			root.Child(build(i, 0))
		}
	}
	return strings.Split(root.String(), "\n")
}

func assessmentCompletion(d *course.Detail, mode int) (done, total int) {
	if d == nil {
		return 0, 0
	}
	if mode == 1 {
		total = len(d.Works)
		for _, w := range d.Works {
			if aggregation.IsCompletedWorkStatus(course.WorkDisplayStatus(w)) {
				done++
			}
		}
		return done, total
	}
	if mode == 2 {
		total = len(d.Exams)
		for _, e := range d.Exams {
			if aggregation.IsCompletedExamStatus(e.Status) {
				done++
			}
		}
		return done, total
	}
	return 0, 0
}

func (m *appModel) assessmentDetailPanel(w, h int) string {
	c := m.visible[m.cursor]
	width := w - 4
	titleStyle := stylePanelTitleDim
	if m.focus == focusDetail {
		titleStyle = stylePanelTitle
	}
	kindLabel := labels[kinds[m.mode]]
	rows := m.visibleRows()
	header := titleStyle.Render(kindLabel) + " " + styleBadgeMuted.Render(fmt.Sprintf("%d", len(rows)))
	if len(m.items) > 0 {
		header += " " + styleBadgeSuccess.Render(fmt.Sprintf("已选 %d", len(m.items)))
	}
	if m.detail != nil {
		done, total := assessmentCompletion(m.detail, m.mode)
		statText := fmt.Sprintf("%d/%d %s", done, total, formatPercent(done, total))
		statStyle := styleMuted
		if total > 0 && done >= total {
			statStyle = styleSuccess
		} else if done > 0 {
			statStyle = styleSecondary
		}
		statView := statStyle.Render(statText)
		if lipgloss.Width(header)+1+lipgloss.Width(statView) <= width {
			header = spread(header, statView, width)
		}
	}
	lines := []string{
		header,
		styleMuted.Render(truncateDisplay(c.CourseName, width)),
		styleHeaderRule.Render(strings.Repeat("─", max(1, width))),
	}
	switch {
	case m.detailError != "":
		lines = append(lines, styleDanger.Render(truncateDisplay(m.detailError, width)))
	case c.State == 1:
		lines = append(lines, styleMuted.Render("课程已结束"))
	case m.detail == nil:
		lines = append(lines, renderLoading(m.spinner, "正在获取"+kindLabel, width))
	default:
		d := m.detail
		reasonKey := "works_error"
		if m.mode == 2 {
			reasonKey = "exams_error"
		}
		if slices.Contains(d.PartialReasons, reasonKey) {
			lines = append(lines, styleWarning.Render(kindLabel+"加载失败"))
		}
		if len(rows) == 0 && !slices.Contains(d.PartialReasons, reasonKey) {
			lines = append(lines, styleMuted.Render("暂无"+kindLabel))
		}
		count := max(0, h-2-len(lines))
		start := contentWindowStart(rows, m.row, count)
		for i := start; i < len(rows) && count > 0; i++ {
			r := rows[i]
			height := 1
			if r.deadline != "" {
				height++
			}
			if height > count && i > start {
				break
			}
			mark, fg := "    ", colorSubtle
			if r.id != "" {
				mark = "[ ] "
			}
			if m.items[r.id] {
				mark, fg = "[✓] ", colorSuccess
			}
			status := truncateDisplay(r.status, width/3)
			available := width - 1 - lipgloss.Width(mark+status)
			left := []styledSpan{{text: mark, fg: fg, bold: m.items[r.id]}, {text: truncateDisplay(r.title, available), plain: true}}
			right := []styledSpan{{text: status, fg: statusColor(r.status)}}
			lines = append(lines, renderRow(m.focus == focusDetail && i == m.row, left, right, width))
			count--
			if r.deadline != "" && count > 0 {
				lines = append(lines, styleMuted.Render(truncateDisplay("    "+r.deadline, width)))
				count--
			}
		}
	}
	return panel(lines, m.focus == focusDetail, w, h)
}

func contentWindowStart(rows []contentRow, cursor, height int) int {
	if len(rows) == 0 {
		return 0
	}
	start := min(cursor, len(rows)-1)
	used := 1
	if rows[start].deadline != "" {
		used++
	}
	for start > 0 {
		size := 1
		if rows[start-1].deadline != "" {
			size++
		}
		if used+size > height/2 {
			break
		}
		used += size
		start--
	}
	return start
}

func (m *appModel) searchWidth() int {
	w := m.width
	if w >= 72 {
		w = max(24, (w-16)*2/5)
	}
	return max(5, w-10)
}
