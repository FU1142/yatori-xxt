package activity

import (
	"context"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"strconv"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var (
	chapterFetchCardsAction     func(*xuexitongApi.Session, *aggregation.ChapterList, []int, int, int, int, int) ([]aggregation.Card, []xuexitongApi.Point, error)
	pageMobileChapterCardAction = aggregation.FetchChapterCardContext
	parsePointsAction           = xuexitongApi.ParsePoints
)

type coursePointSummary struct {
	TotalChapters      int
	UnfinishedChapters int
	TotalPoints        int
	FinishedPoints     int
	DeferredPoints     int
	Unfinished         []unfinishedChapterPoint
	CompletedNodes     map[int]bool
}

type unfinishedChapterPoint struct {
	NodeID         int
	Label          string
	Name           string
	FinishedPoints int
	TotalPoints    int
	OpenLock       int
}

func (activity *XXTActivity) defaultScanCourse(ctx context.Context, session *workerSession, course *aggregation.Course, completed map[string]struct{}, blocked []blockedNode) (scanResult, error) {
	result := scanResult{unresolved: map[string]struct{}{}}
	key := atoiOrZero(course.Key)
	chapterOutline, _, err := safePullCourseChapterContext(ctx, session.remoteSession, course.Cpi, key)
	if err != nil {
		if isEmptyChapterErr(err) {
			return result, fmt.Errorf("课程章节为空或异常: %w", err)
		}
		return result, err
	}
	if len(chapterOutline.Knowledge) == 0 {
		return result, fmt.Errorf("课程章节为空")
	}

	result.chapters = &chapterOutline

	activity.logCourse(course, fmt.Sprintf("获取课程章节成功 (共 %d 个)", len(chapterOutline.Knowledge)))

	nodes := make([]int, 0, len(chapterOutline.Knowledge))
	for _, item := range chapterOutline.Knowledge {
		nodes = append(nodes, item.ID)
	}
	courseID := atoiOrZero(course.CourseID)
	userID := atoiOrZero(session.remoteSession.UserID)
	chapterProgress, err := fetchChapterPointStatus(ctx, session.remoteSession, nodes, &chapterOutline, key, userID, course.Cpi, courseID)
	if err != nil {
		return result, fmt.Errorf("获取章节任务点状态失败: %w", err)
	}

	blockedSet := map[int]struct{}{}
	for _, node := range blocked {
		blockedSet[node.nodeID] = struct{}{}
	}

	for index, nodeID := range nodes {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if len(blockedSet) > 0 {
			if _, ok := blockedSet[nodeID]; !ok {
				continue
			}
		}
		nodeFinished, err := activity.handleCompletedNode(ctx, course, session, chapterProgress, index, courseID, key)
		if err != nil {
			return result, err
		}
		if nodeFinished && len(activity.User.TaskTargets) == 0 {
			continue
		}
		nodeUnits, nodeBlocked, nodeUnresolved, err := activity.safeScanNode(ctx, session, course, chapterOutline, chapterProgress, nodes, index, key, courseID, completed)
		if err != nil {
			return result, err
		}
		mergeScanIssues(result.unresolved, nodeUnresolved)
		result.units = append(result.units, nodeUnits...)
		if nodeBlocked {
			result.blocked = append(result.blocked, buildBlockedNode(chapterOutline, chapterProgress, index, nodeID))
		} else if !nodeFinished && len(nodeUnits) == 0 && len(nodeUnresolved) == 0 && len(activity.User.TaskTargets) == 0 && index < len(chapterProgress.Knowledge) {
			remaining := chapterRemainingPoints(chapterProgress.Knowledge[index])
			confirmed := 0
			for key := range completed {
				parts := strings.Split(key, ":")
				if len(parts) >= 3 && parts[1] == course.Key && parts[2] == strconv.Itoa(nodeID) {
					confirmed++
				}
			}
			if remaining > confirmed {
				result.unresolved[scanIssueKey(course, index, "missing_units", nodeID, 0)] = struct{}{}
			}
		}
	}
	return result, nil
}

func buildBlockedNode(chapterOutline aggregation.ChapterList, chapterProgress aggregation.ChapterList, index int, nodeID int) blockedNode {
	node := blockedNode{nodeID: nodeID}
	if index >= 0 && index < len(chapterOutline.Knowledge) {
		item := chapterOutline.Knowledge[index]
		node.label = item.Label
		node.name = item.Name
		node.status = item.Status
	}
	if node.status == "close" && index >= 0 && index < len(chapterProgress.Knowledge) {
		node.unavailablePoints = chapterRemainingPoints(chapterProgress.Knowledge[index])
	}
	return node
}

func safePullCourseChapterContext(ctx context.Context, remoteSession *xuexitongApi.Session, cpi, key int) (chapters aggregation.ChapterList, ok bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("课程章节数据异常: %v", recovered)
		}
	}()
	return coursepkg.PullCourseChaptersContext(ctx, remoteSession, cpi, key)
}

func isEmptyChapterErr(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "课程章节为空") ||
		(strings.Contains(text, "课程章节数据异常:") &&
			strings.Contains(text, "index out of range [0] with length 0"))
}

func isChapterDataUnavailable(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "课程章节响应缺少 data") ||
		strings.Contains(text, "课程章节响应缺少 course.data")
}

func (activity *XXTActivity) handleCompletedNode(ctx context.Context, course *aggregation.Course, session *workerSession, chapterProgress aggregation.ChapterList, index int, courseID int, classID int) (bool, error) {
	if index < 0 || index >= len(chapterProgress.Knowledge) {
		return false, nil
	}
	item := chapterProgress.Knowledge[index]
	if item.PointTotal == 0 && item.PointFinished == 0 {
		err := aggregation.OpenChapterContext(ctx, session.remoteSession, strconv.Itoa(courseID), strconv.Itoa(classID), strconv.Itoa(item.ID), strconv.Itoa(course.Cpi))
		if err != nil {
			activity.logCourse(course, "零任务点遍历失败: "+err.Error())
		}
	}
	return item.PointTotal >= 0 && item.PointTotal == item.PointFinished, nil
}

func chapterRemainingPoints(item aggregation.KnowledgeItem) int {
	remaining := item.PointTotal - item.PointFinished
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (activity *XXTActivity) defaultScanNode(ctx context.Context, session *workerSession, course *aggregation.Course, chapterOutline aggregation.ChapterList, chapterProgress aggregation.ChapterList, nodes []int, index int, classID int, courseID int, completed map[string]struct{}) ([]taskUnit, bool, map[string]struct{}, error) {
	if index < 0 || index >= len(chapterOutline.Knowledge) {
		activity.logCourse(course, fmt.Sprintf("章节索引异常: %d", index))
		return nil, false, scanIssueSet(scanIssueKey(course, index, "scan_error", 0, 0)), nil
	}
	knowledge := chapterOutline.Knowledge[index]
	if index < len(chapterProgress.Knowledge) {
		knowledge = chapterProgress.Knowledge[index]
	}

	var cards []aggregation.Card
	var fetchCards []xuexitongApi.Point
	var err error
	if chapterFetchCardsAction != nil {
		cards, fetchCards, err = chapterFetchCardsAction(session.remoteSession, &chapterOutline, nodes, index, courseID, classID, course.Cpi)
	} else {
		cards, fetchCards, err = aggregation.FetchChapterPointsContext(ctx, session.remoteSession, &chapterOutline, nodes, index, courseID, classID, course.Cpi)
	}
	if err != nil {
		if isBlockedNodeErr(err) {
			return nil, true, nil, nil
		}
		activity.logCourse(course, "拉取卡片信息失败: "+err.Error())
		activity.reportProgress(ProgressUpdate{CourseKey: course.Key, CurrentCourse: course.CourseName,
			UnitResult: &UnitResult{Key: scanIssueKey(course, index, "scan_error", 0, 0), Title: knowledge.Name, Status: "unresolved", Error: err.Error()}})
		return nil, false, scanIssueSet(scanIssueKey(course, index, "scan_error", 0, 0)), nil
	}
	mediaPoints, chapterWorkPoints, documentPoints, hyperlinkPoints, livePoints, _ := parsePointsAction(fetchCards)

	units := make([]taskUnit, 0)
	unresolved := map[string]struct{}{}
	appendUnit := func(unit taskUnit) {
		if _, exists := completed[unit.Key]; exists {
			return
		}
		unit.Meta.CourseKey = course.Key
		unit.Meta.KnowledgeID = knowledge.ID
		if !activity.allowsItem(course.Key, unit.Meta.ItemID) {
			return
		}
		units = append(units, unit)
	}

	for _, mediaPoint := range mediaPoints {
		if err := ctx.Err(); err != nil {
			return units, false, nil, err
		}
		selectedPoint := mediaPoint
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, mediaTaskKeyKind(selectedPoint), selectedPoint.KnowledgeID, selectedPoint.CardIndex, selectedPoint.ObjectID, selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,
			KnowledgeID:    knowledge.ID,
			Kind:           mediaTaskKind(selectedPoint),
			Title:          selectedPoint.Title,
		}
		appendUnit(taskUnit{
			Key:    buildTaskKey(mediaTaskKeyKind(selectedPoint), course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, selectedPoint.ObjectID, selectedPoint.JobID, selectedPoint.Title),
			Meta:   meta,
			Serial: true,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runMediaTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, taskPrefetch{})
			},
		})
	}

	for _, documentPoint := range documentPoints {
		isDocumentRead := documentPoint.Type == xuexitongApi.InsertReadV2
		selectedPoint := documentPoint
		itemKind := "document"
		if selectedPoint.Type == xuexitongApi.InsertReadV2 {
			itemKind = "reading"
		}
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, itemKind, selectedPoint.KnowledgeID, selectedPoint.CardIndex, selectedPoint.ObjectID, selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,
			Kind:           "文档",
			Title:          selectedPoint.Title,
		}
		appendUnit(taskUnit{
			Key:          buildTaskKey("document", course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.JobID, selectedPoint.Title),
			Meta:         meta,
			DocumentRead: isDocumentRead,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runDocumentTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, courseID)
			},
		})
	}

	if activity.chapterTestEnabled() {
		for _, workPoint := range chapterWorkPoints {
			selectedPoint := workPoint
			title := "work-" + selectedPoint.WorkID
			meta := taskMeta{
				ItemID:         coursepkg.TaskPointID(course.Key, "chapter_test", selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.WorkID, title),
				CourseName:     course.CourseName,
				KnowledgeLabel: knowledge.Label,
				KnowledgeName:  knowledge.Name,
				KnowledgeID:    knowledge.ID,
				Kind:           "章节测试",
				Title:          title,
			}
			appendUnit(taskUnit{
				Key:    buildTaskKey("work", course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.WorkID, title),
				Serial: true,
				Meta:   meta,
				Run: func(ctx context.Context, worker *workerSession) error {
					return activity.runChapterWorkTask(ctx, worker, meta, *course, selectedPoint, taskPrefetch{})
				},
			})
		}
	}

	for _, hyperlinkPoint := range hyperlinkPoints {
		selectedPoint := hyperlinkPoint
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, "hyperlink", selectedPoint.KnowledgeID, selectedPoint.CardIndex, selectedPoint.ObjectID, selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,
			Kind:           "外链",
			Title:          selectedPoint.Title,
		}
		appendUnit(taskUnit{
			Key:  buildTaskKey("hyperlink", course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", "", selectedPoint.Title),
			Meta: meta,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runHyperlinkTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, courseID, taskPrefetch{})
			},
		})
	}

	for _, livePoint := range livePoints {
		selectedPoint := livePoint
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, "live", selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,
			Kind:           "直播",
			Title:          selectedPoint.Title,
		}
		appendUnit(taskUnit{
			Key:  buildTaskKey("live", course.Key, selectedPoint.KnowledgeID, selectedPoint.CardIndex, "", "", selectedPoint.Title),
			Meta: meta,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runLiveTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, courseID, taskPrefetch{})
			},
		})
	}

	microCourseUnits, microCourseBlocked, microCourseUnresolved := activity.scanMicroCourseUnits(ctx, session, course, knowledge, cards, classID, courseID)
	mergeScanIssues(unresolved, microCourseUnresolved)
	if microCourseBlocked {
		return units, true, nil, nil
	}
	for _, unit := range microCourseUnits {
		appendUnit(unit)
	}

	if len(units) == 0 && len(mediaPoints) == 0 && len(chapterWorkPoints) == 0 && len(documentPoints) == 0 && len(hyperlinkPoints) == 0 && len(livePoints) == 0 {
		activity.logCourse(course, fmt.Sprintf("[%s %s] 课程对应章节无可处理任务节点，已自动跳过", knowledge.Label, knowledge.Name))
	}
	return units, false, unresolved, nil
}

func (activity *XXTActivity) safeScanNode(ctx context.Context, session *workerSession, course *aggregation.Course, chapterOutline aggregation.ChapterList, chapterProgress aggregation.ChapterList, nodes []int, index int, classID int, courseID int, completed map[string]struct{}) (units []taskUnit, blocked bool, unresolved map[string]struct{}, err error) {
	activity.ensureDefaults()
	defer func() {
		if r := recover(); r != nil {
			label, name := chapterTitle(chapterOutline, index)
			knowledgeID := 0
			if index >= 0 && index < len(nodes) {
				knowledgeID = nodes[index]
			}
			activity.logCourse(course, fmt.Sprintf("[%s %s] 章节扫描异常 scan_error: %v", label, name, r))
			units = nil
			blocked = false
			unresolved = scanIssueSet(scanIssueKey(course, index, "scan_error", knowledgeID, 0))
		}
	}()
	return activity.scanNode(ctx, session, course, chapterOutline, chapterProgress, nodes, index, classID, courseID, completed)
}

func chapterTitle(chapterOutline aggregation.ChapterList, index int) (string, string) {
	if index < 0 || index >= len(chapterOutline.Knowledge) {
		return "", ""
	}
	item := chapterOutline.Knowledge[index]
	return item.Label, item.Name
}

func scanIssueKey(course *aggregation.Course, chapterIndex int, reason string, knowledgeID int, cardIndex int) string {
	courseKey := ""
	if course != nil {
		courseKey = course.Key
	}
	return fmt.Sprintf("%s:%d:%s:%d:%d", courseKey, chapterIndex, reason, knowledgeID, cardIndex)
}

func scanIssueSet(key string) map[string]struct{} {
	if key == "" {
		return nil
	}
	return map[string]struct{}{key: {}}
}

func addScanIssue(items map[string]struct{}, key string) {
	if items == nil || key == "" {
		return
	}
	items[key] = struct{}{}
}

func mergeScanIssues(target map[string]struct{}, source map[string]struct{}) {
	for key := range source {
		addScanIssue(target, key)
	}
}

func buildTaskKey(kind string, courseKey string, knowledgeID int, cardIndex int, objectID string, jobID string, title string) string {
	return fmt.Sprintf("%s:%s:%d:%d:%s:%s:%s", kind, courseKey, knowledgeID, cardIndex, objectID, jobID, title)
}

func mediaTaskKind(mediaPoint xuexitongApi.VideoPoint) string {
	if mediaPoint.Type == xuexitongApi.InsertAudio {
		return "音频"
	}
	return "视频"
}

func mediaTaskKeyKind(mediaPoint xuexitongApi.VideoPoint) string {
	if mediaPoint.Type == xuexitongApi.InsertAudio {
		return "audio"
	}
	return "video"
}

func isBlockedNodeErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "章节未开放")
}

func atoiOrZero(value string) int {
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return number
}
