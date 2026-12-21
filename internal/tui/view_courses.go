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
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type coursesPane struct {
	courses, visible                 []aggregation.Course
	cursor                           int
	selected                         map[string]bool
	filter                           textinput.Model
	searching, loading, focused      bool
	catalogError, detailError        string
	generation                       int
	cancel                           context.CancelFunc
	detail                           *course.Detail
	row                              int
	rows                             []contentRow
	items                            map[string]bool
	startIDs, startNames, startItems []string
	startKind                        int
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

func (m *appModel) stopRequests() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.generation++
}

func (m *appModel) resetCourses() {
	m.stopRequests()
	m.coursesPane = coursesPane{
		generation: m.generation, selected: map[string]bool{}, filter: newInput("课程或教师", 80, m.searchWidth(), false),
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
	m.focused = false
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
		return m.applyFilter()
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
	case "a":
		m.modal = modalAccounts
		for i, a := range m.accounts {
			if a.ID == m.client.settings.ActiveID {
				m.accountCursor = i
			}
		}
	case ",":
		return m.openSettings()
	case "r":
		return m.loadCatalog(true)
	case "s":
		m.openStart()
	default:
		if m.focused {
			return m.updateContent(key)
		}
		switch key {
		case "/":
			m.searching = true
			return m.filter.Focus()
		case "esc":
			clear(m.selected)
			if m.filter.Value() != "" && !m.loading {
				m.filter.Reset()
				return m.applyFilter()
			}
		case "enter", "right", "l":
			if len(m.visible) > 0 {
				m.focused = true
			}
		case " ":
			if len(m.visible) > 0 {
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
	switch key {
	case "esc", "left", "h":
		m.focused = false
		clear(m.items)
	case " ", "enter":
		if len(m.rows) == 0 {
			return nil
		}
		r := m.rows[m.row]
		switch {
		case r.id == "":
			m.notice = "此项不可执行"
		case m.items[r.id]:
			delete(m.items, r.id)
		case len(m.items) > 0 && m.startKind != r.kind:
			m.notice = "作业和考试请分批选择"
		default:
			m.startKind = r.kind
			m.items[r.id] = true
		}
	default:
		m.row = move(m.row, len(m.rows), key)
	}
	return nil
}

func (m *appModel) openStart() {
	m.startIDs, m.startNames, m.startItems = nil, nil, nil
	if !m.focused {
		m.startKind = 0
	}
	if len(m.visible) == 0 {
		m.notice = "请先选择课程"
		return
	}
	current := m.visible[m.cursor]
	if m.focused {
		if len(m.items) == 0 {
			m.notice = "请用空格选择项目"
			return
		}

		for id := range m.items {
			m.startItems = append(m.startItems, id)
		}
		slices.Sort(m.startItems)
	}
	for _, c := range m.courses {
		pick := m.selected[c.Key]
		if m.focused || len(m.selected) == 0 {
			pick = c.Key == current.Key
		}
		if pick && c.Key != "" {
			m.startIDs = append(m.startIDs, c.Key)
			m.startNames = append(m.startNames, c.CourseName)
		}
	}
	if len(m.startIDs) == 0 {
		m.notice = "没有有效课程"
		return
	}
	m.modal = modalStart
}

func (m *appModel) updateStart(key string) tea.Cmd {
	if key == "esc" {
		m.modal = modalNone
		return nil
	}
	if key != "enter" {
		if !m.focused {
			m.startKind = move(m.startKind, len(kinds), key)
		}
		return nil
	}
	a, ok := m.activeAccount()
	if !ok || len(m.startIDs) == 0 {
		return nil
	}
	u := config.Batch{AccountID: a.ID, Kind: kinds[m.startKind], Courses: m.startIDs}
	if m.focused {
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

func (m *appModel) startView() (string, []string) {
	w := min(62, m.width-4)
	inner := w - 4
	title := fmt.Sprintf("整门课程  %d 门", len(m.startIDs))
	if m.focused {
		title = fmt.Sprintf("所选%s  %d 项", labels[kinds[m.startKind]], len(m.startItems))
	}
	lines := []string{
		stylePanelTitle.Render(title),
		styleTextStrong.Render(truncateDisplay(strings.Join(m.startNames, "、"), inner)),
	}
	if !m.focused {
		for i, k := range kinds {
			lines = append(lines, choice(i == m.startKind, labels[k], inner))
		}
	}
	note := "答案保存到平台，不交卷"
	if m.startKind == 0 {
		note = "章节测试答全后交卷"
	}
	lines = append(lines, styleWarning.Render(truncateDisplay(note, inner)))
	return stylePanelFocused.Width(w - 2).Render(strings.Join(lines, "\n")), []string{
		keyHint("Enter", "开始"),
		keyHint("Esc", "返回"),
	}
}

func (m *appModel) courseView() (string, []string) {
	hints := []string{
		keyHint("a", "账号"),
		keyHint(",", "设置"),
		keyHint("/", "搜索"),
		keyHint("Space", "多选"),
		keyHint("Enter", "详情"),
		keyHint("s", "开始"),
		keyHint("r", "刷新"),
		keyHint("q", "退出"),
	}
	if m.focused {
		hints = []string{
			keyHint("Space", "选择"),
			keyHint("↑↓", "移动"),
			keyHint("s", "开始"),
			keyHint("Esc", "返回"),
		}
	}
	if m.searching {
		hints = []string{
			keyHint("Enter", "确认"),
			keyHint("Esc", "清空"),
		}
	}
	h := m.contentHeight()
	w := m.width
	if w < 72 {
		if m.focused {
			return m.detailPanel(w, h), hints
		}
		return m.listPanel(w, h), hints
	}
	left := max(29, w*2/5)
	return lipgloss.JoinHorizontal(lipgloss.Top, m.listPanel(left, h), m.detailPanel(w-left, h)), hints
}

func (m *appModel) listPanel(w, h int) string {
	titleStyle := stylePanelTitle
	if m.focused {
		titleStyle = stylePanelTitleDim
	}
	header := titleStyle.Render("课程") + " " + styleBadgeMuted.Render(fmt.Sprintf("%d", len(m.visible)))
	if len(m.selected) > 0 {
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
	count := h - 4
	start := windowStart(m.cursor, len(m.visible), count)
	for i := start; i < min(start+count, len(m.visible)); i++ {
		c := m.visible[i]
		markText, markFg, markBold := "[ ] ", colorSubtle, false
		if m.selected[c.Key] {
			markText, markFg, markBold = "[✓] ", colorSuccess, true
		}
		stat := fmt.Sprintf("%d/%d %s", c.JobFinishCount, c.JobCount, formatPercent(c.JobFinishCount, c.JobCount))
		statFg := colorSecondary
		statBold := false
		switch {
		case c.State == 1:
			stat, statFg = "已结束", colorMuted
		case !c.IsStart:
			stat, statFg = "未开课", colorWarning
		case c.JobCount > 0 && c.JobFinishCount >= c.JobCount:
			statFg, statBold = colorSuccess, true
		case c.JobFinishCount == 0:
			statFg = colorMuted
		}
		nameWidth := max(4, w-11-lipgloss.Width(stat))
		left := []styledSpan{
			{text: markText, fg: markFg, bold: markBold},
			{text: truncateDisplay(c.CourseName, nameWidth), plain: true},
		}
		right := []styledSpan{{text: stat, fg: statFg, bold: statBold}}
		lines = append(lines, renderRow(i == m.cursor, left, right, w-4))
	}
	return panel(lines, !m.focused, w, h)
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
		return panel([]string{stylePanelTitleDim.Render("课程详情")}, false, w, h)
	}
	c := m.visible[m.cursor]
	width := w - 4
	titleStyle := styleTextStrong
	if m.focused {
		titleStyle = stylePanelTitle
	}
	lines := []string{titleStyle.Render(truncateDisplay(c.CourseName, width))}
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
	if m.detail != nil && len(m.detail.Chapters.Knowledge) == 0 && !slices.Contains(m.detail.PartialReasons, "chapters_error") && h >= 14 {
		lines = append(lines, styleMuted.Render("暂无章节"))
	}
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
		lines = append(lines, renderLoading(m.spinner, "正在获取详情", width))
	default:
		d := m.detail
		header := stylePanelTitle.Render(fmt.Sprintf("作业 %d  考试 %d", len(d.Works), len(d.Exams)))
		if d.Incomplete {
			header += " " + styleWarning.Render("部分未加载  r 刷新")
		}
		for _, reason := range d.PartialReasons {
			name := map[string]string{"chapters_error": "章节", "works_error": "作业", "exams_error": "考试"}[reason]
			if name != "" {
				lines = append(lines, styleWarning.Render(name+"加载失败"))
			}
		}
		lines = append(lines, header)
		if len(m.rows) == 0 && !d.Incomplete {
			lines = append(lines, styleMuted.Render("暂无作业和考试"))
		}
		count := max(0, h-2-len(lines))
		start := contentWindowStart(m.rows, m.row, count)
		for i := start; i < len(m.rows) && count > 0; i++ {
			r := m.rows[i]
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
			badge := colorPrimary
			if kinds[r.kind] == config.TaskKindExams {
				badge = colorAccent
			}
			tag := "【" + labels[kinds[r.kind]] + "】 "
			status := truncateDisplay(r.status, width/3)
			available := width - 3 - lipgloss.Width(mark+tag+status)
			left := []styledSpan{{text: mark, fg: fg, bold: m.items[r.id]}, {text: tag, fg: badge, bold: true}, {text: truncateDisplay(r.title, available), plain: true}}
			right := []styledSpan{{text: status, fg: statusColor(r.status)}}
			lines = append(lines, renderRow(m.focused && i == m.row, left, right, width))
			count--
			if r.deadline != "" && count > 0 {
				lines = append(lines, styleMuted.Render(truncateDisplay("      "+r.deadline, width)))
				count--
			}
		}
	}
	return panel(lines, m.focused, w, h)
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
		w = max(29, w*2/5)
	}
	return max(5, w-10)
}
