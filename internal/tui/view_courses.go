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
	section, row                     int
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
	m.row, m.section = 0, 0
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
		m.rows = contentRows(v.data, m.section)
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
	title     string
	kind      string
	status    string
	stat      string
	isChapter bool
	completed bool
	ids       []string
}

var pointNames = map[string]string{"video": "视频", "audio": "音频", "chapter_test": "章节测试", "document": "文档", "reading": "阅读", "hyperlink": "链接", "live": "直播", "microcourse": "微课"}

func contentRows(d *course.Detail, section int) []contentRow {
	var rows []contentRow
	add := func(row contentRow, id string, runnable bool) {
		if runnable && id != "" {
			row.ids = []string{id}
		}
		rows = append(rows, row)
	}
	switch section {
	case 0:
		byChapter := map[int][]course.TaskPoint{}
		for _, p := range d.TaskPoints {
			byChapter[p.ChapterID] = append(byChapter[p.ChapterID], p)
		}
		points := func(ps []course.TaskPoint) {
			for _, p := range ps {
				kind := pointNames[p.Kind]
				if kind == "" {
					kind = p.Module
				}
				done := p.Completed != nil && *p.Completed
				add(contentRow{title: p.Title, kind: kind, completed: done}, p.ID, course.TaskPointRunnable(p))
			}
		}
		for _, ch := range d.Chapters.Knowledge {
			ps := byChapter[ch.ID]
			chapter := contentRow{
				title:     strings.TrimSpace(ch.Label + " " + ch.Name),
				stat:      fmt.Sprintf("%d/%d", ch.PointFinished, ch.PointTotal),
				isChapter: true,
				completed: ch.PointTotal > 0 && ch.PointFinished >= ch.PointTotal,
			}
			for _, p := range ps {
				if p.ID != "" && course.TaskPointRunnable(p) {
					chapter.ids = append(chapter.ids, p.ID)
				}
			}
			rows = append(rows, chapter)
			points(ps)
			delete(byChapter, ch.ID)
		}
		for _, p := range d.TaskPoints {
			if ps, ok := byChapter[p.ChapterID]; ok {
				points(ps)
				delete(byChapter, p.ChapterID)
			}
		}
	case 1:
		for _, w := range d.Works {
			add(contentRow{title: w.Name, status: w.Status}, course.WorkID(d.Course.Key, w), course.WorkRunnable(w))
		}
	case 2:
		for _, e := range d.Exams {
			add(contentRow{title: e.Name, status: e.Status}, course.ExamID(d.Course.Key, e), course.ExamRunnable(e))
		}
	case 3:
		for _, doc := range d.Documents {
			add(contentRow{title: doc.Name}, "", false)
		}
	}
	return rows
}

func (m *appModel) updateContent(key string) tea.Cmd {
	switch key {
	case "esc", "left", "h":
		m.focused = false
		clear(m.items)
	case "tab", "right", "shift+tab":
		if len(m.items) > 0 {
			m.notice = "请先取消选择或开始执行"
			return nil
		}
		step := 1
		if key == "shift+tab" {
			step = 3
		}
		m.section = (m.section + step) % 4
		m.row = 0
		if m.detail != nil {
			m.rows = contentRows(m.detail, m.section)
		}
	case " ", "enter":
		if len(m.rows) == 0 {
			return nil
		}
		ids := m.rows[m.row].ids
		if len(ids) == 0 {
			m.notice = "此项不可执行"
			return nil
		}
		selectAll := slices.ContainsFunc(ids, func(id string) bool { return !m.items[id] })
		for _, id := range ids {
			if selectAll {
				m.items[id] = true
			} else {
				delete(m.items, id)
			}
		}
	default:
		m.row = move(m.row, len(m.rows), key)
	}
	return nil
}

func (m *appModel) openStart() {
	m.startIDs, m.startNames, m.startItems = nil, nil, nil
	m.startKind = 0
	if len(m.visible) == 0 {
		m.notice = "请先选择课程"
		return
	}
	current := m.visible[m.cursor]
	if m.focused {
		if len(m.items) == 0 || m.section >= len(kinds) {
			m.notice = "请用空格选择章节或项目"
			return
		}
		m.startKind = m.section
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
		if u.Kind == config.TaskKindTaskPoints {
			for _, p := range m.detail.TaskPoints {
				if m.items[p.ID] && !slices.Contains(target.ChapterIDs, p.ChapterID) {
					target.ChapterIDs = append(target.ChapterIDs, p.ChapterID)
				}
			}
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
			keyHint("Tab", "切换内容"),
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
			markText, markFg, markBold = "[x] ", colorSuccess, true
		}
		stat := formatPercent(c.JobFinishCount, c.JobCount)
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

func pointKindColor(kind string) lipgloss.TerminalColor {
	switch kind {
	case "视频", "音频", "微课", "直播":
		return colorSecondary
	case "章节测试":
		return colorWarning
	case "文档", "阅读":
		return colorAccent
	default:
		return colorMuted
	}
}

func statusColor(status string) lipgloss.TerminalColor {
	switch {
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
	stat := fmt.Sprintf("%d / %d", c.JobFinishCount, c.JobCount)
	statStyled := styleSecondary.Render(stat)
	if c.JobCount > 0 && c.JobFinishCount >= c.JobCount {
		statStyled = styleSuccess.Render(stat)
	}
	lines = append(lines, spread(styleMuted.Render(truncateDisplay(c.CourseTeacher, width-len(stat)-1)), statStyled, width))
	if h >= 12 {
		lines = append(lines, renderProgressBar(c.JobFinishCount, c.JobCount, width), "")
	}
	switch {
	case m.detailError != "":
		lines = append(lines, styleDanger.Render(truncateDisplay(m.detailError, width)))
	case c.State == 1:
		lines = append(lines, styleMuted.Render("课程已结束"))
	case m.detail == nil:
		lines = append(lines, renderLoading(m.spinner, "正在获取详情", width))
	default:
		d := m.detail
		var titles []string
		wideTabs := width >= 44
		for i, name := range []string{"章节", "作业", "考试", "资料"} {
			n := []int{len(d.Chapters.Knowledge), len(d.Works), len(d.Exams), len(d.Documents)}[i]
			if wideTabs {
				name += fmt.Sprintf(" %d", n)
			}
			if i == m.section {
				if wideTabs {
					name = styleTabActive.Render(name)
				} else {
					name = styleTabActiveCompact.Render(name)
				}
			} else {
				if wideTabs {
					name = styleTabInactive.Render(name)
				} else {
					name = styleTabInactiveCompact.Render(name)
				}
			}
			titles = append(titles, name)
		}
		sep := " "
		if !wideTabs {
			sep = "  "
		}
		lines = append(lines, strings.Join(titles, sep))
		if d.Incomplete || d.TaskPointsIncomplete {
			lines = append(lines, styleWarning.Render("部分内容未加载  r 刷新"))
		}
		count := h - 2 - len(lines)
		start := windowStart(m.row, len(m.rows), count)
		if len(m.rows) == 0 {
			lines = append(lines, styleMuted.Render("暂无内容"))
		}
		for i := start; i < min(len(m.rows), start+count); i++ {
			r := m.rows[i]
			sel := m.focused && i == m.row
			markText, markFg, markBold := "    ", colorSubtle, false
			if len(r.ids) > 0 {
				markText = "[ ] "
				selected := 0
				for _, id := range r.ids {
					if m.items[id] {
						selected++
					}
				}
				if selected == len(r.ids) {
					markText, markFg, markBold = "[x] ", colorSuccess, true
				} else if selected > 0 {
					markText, markFg, markBold = "[-] ", colorWarning, true
				}
			}
			left := []styledSpan{{text: markText, fg: markFg, bold: markBold}}
			var right []styledSpan
			used := 6
			switch {
			case r.isChapter:
				statFg := colorMuted
				if r.completed {
					statFg = colorSuccess
				} else if r.stat != "0/0" {
					statFg = colorSecondary
				}
				if r.stat != "" {
					right = []styledSpan{{text: r.stat, fg: statFg, bold: r.completed}}
					used += lipgloss.Width(r.stat) + 1
				}
				left = append(left, styledSpan{text: truncateDisplay(r.title, max(4, width-used)), plain: true, bold: true})
			case r.kind != "":
				left = append(left, styledSpan{text: "  ", plain: true})
				used += 2
				if r.completed {
					left = append(left, styledSpan{text: "已完成 ", fg: colorSuccess, bold: true})
					used += 7
				}
				left = append(left, styledSpan{text: r.kind + "  ", fg: pointKindColor(r.kind), bold: true})
				used += lipgloss.Width(r.kind) + 2
				left = append(left, styledSpan{text: truncateDisplay(r.title, max(4, width-used)), plain: true})
			case r.status != "":
				left = append(left, styledSpan{text: r.status + "  ", fg: statusColor(r.status), bold: true})
				used += lipgloss.Width(r.status) + 2
				left = append(left, styledSpan{text: truncateDisplay(r.title, max(4, width-used)), plain: true})
			default:
				left = append(left, styledSpan{text: truncateDisplay(r.title, max(4, width-used)), plain: true})
			}
			lines = append(lines, renderRow(sel, left, right, width))
		}
	}
	return panel(lines, m.focused, w, h)
}

func (m *appModel) searchWidth() int {
	w := m.width
	if w >= 72 {
		w = max(29, w*2/5)
	}
	return max(5, w-10)
}
