package activity

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var (
	chapterFetchCardsAction     func(*xuexitongApi.Session, *aggregation.ChapterList, []int, int, int, int, int) ([]aggregation.Card, []xuexitongApi.Point, error)
	pageMobileChapterCardAction = aggregation.FetchChapterCardContext
	parsePointsAction           = xuexitongApi.ParsePoints
)

func (activity *XXTActivity) defaultScanCourse(ctx context.Context, session *workerSession, course *aggregation.Course) (scanResult, error) {
	var result scanResult
	key, err := strconv.Atoi(course.Key)
	if err != nil {
		return result, fmt.Errorf("课程标识无效: %w", err)
	}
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

	activity.logCourse(course, fmt.Sprintf("获取课程章节成功 (共 %d 个)", len(chapterOutline.Knowledge)))

	nodes := make([]int, 0, len(chapterOutline.Knowledge))
	for _, item := range chapterOutline.Knowledge {
		nodes = append(nodes, item.ID)
	}
	courseID, err := strconv.Atoi(course.CourseID)
	if err != nil {
		return result, fmt.Errorf("课程 ID 无效: %w", err)
	}
	userID, err := strconv.Atoi(session.remoteSession.UserID)
	if err != nil {
		return result, fmt.Errorf("用户 ID 无效: %w", err)
	}
	chapterProgress, err := coursepkg.FetchChapterPointStatus(ctx, session.remoteSession, nodes, &chapterOutline, key, userID, course.Cpi, courseID)
	if err != nil {
		return result, fmt.Errorf("获取章节任务点状态失败: %w", err)
	}

	return activity.scanChapters(ctx, session, course, chapterProgress, nodes, key, courseID)
}

func (activity *XXTActivity) scanChapters(ctx context.Context, session *workerSession, course *aggregation.Course, chapters aggregation.ChapterList, nodes []int, key, courseID int) (scanResult, error) {
	var result scanResult
	target := activity.Batch.Target
	if target != nil {
		for _, chapterID := range target.ChapterIDs {
			if !slices.Contains(nodes, chapterID) {
				return result, fmt.Errorf("所选章节已失效: %d", chapterID)
			}
		}
	}
	for index, nodeID := range nodes {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		ch := chapters.Knowledge[index]
		if target != nil {
			if !slices.Contains(target.ChapterIDs, nodeID) {
				continue
			}
		} else if ch.PointTotal == ch.PointFinished {
			if ch.PointTotal == 0 {
				if err := aggregation.OpenChapterContext(ctx, session.remoteSession, strconv.Itoa(courseID), strconv.Itoa(key), strconv.Itoa(nodeID), strconv.Itoa(course.Cpi)); err != nil {
					result.failures = append(result.failures, fmt.Sprintf("%s %s: %v", ch.Label, ch.Name, err))
				}
			}
			continue
		}
		units, err := activity.scanNode(ctx, session, course, chapters, nodes, index, key, courseID)
		result.units = append(result.units, units...)
		if err != nil {
			result.failures = append(result.failures, fmt.Sprintf("%s %s: %v", ch.Label, ch.Name, err))
		} else if target == nil && len(units) == 0 && ch.PointTotal > ch.PointFinished {
			result.failures = append(result.failures, fmt.Sprintf("%s %s: 未找到可执行项目", ch.Label, ch.Name))
		}
	}
	return result, nil
}

func safePullCourseChapterContext(ctx context.Context, remoteSession *xuexitongApi.Session, cpi, key int) (chapters aggregation.ChapterList, ok bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("课程章节数据异常: %v", recovered)
		}
	}()
	return aggregation.FetchCourseOutlineContext(ctx, remoteSession, cpi, key)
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

func (activity *XXTActivity) scanNode(ctx context.Context, session *workerSession, course *aggregation.Course, chapterOutline aggregation.ChapterList, nodes []int, index, classID, courseID int) (units []taskUnit, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("章节扫描异常: %v", r)
		}
	}()
	knowledge := chapterOutline.Knowledge[index]
	var cards []aggregation.Card
	var fetchCards []xuexitongApi.Point
	if chapterFetchCardsAction != nil {
		cards, fetchCards, err = chapterFetchCardsAction(session.remoteSession, &chapterOutline, nodes, index, courseID, classID, course.Cpi)
	} else {
		cards, fetchCards, err = aggregation.FetchChapterPointsContext(ctx, session.remoteSession, &chapterOutline, nodes, index, courseID, classID, course.Cpi)
	}
	if err != nil {
		return nil, fmt.Errorf("拉取卡片信息失败: %w", err)
	}
	mediaPoints, chapterWorkPoints, documentPoints, hyperlinkPoints, livePoints, _ := parsePointsAction(fetchCards)
	for _, mediaPoint := range mediaPoints {
		if err := ctx.Err(); err != nil {
			return units, err
		}
		selectedPoint := mediaPoint
		meta := taskMeta{
			ItemID:         coursepkg.TaskPointID(course.Key, mediaTaskKeyKind(selectedPoint), selectedPoint.KnowledgeID, selectedPoint.CardIndex, selectedPoint.ObjectID, selectedPoint.JobID, selectedPoint.Title),
			CourseName:     course.CourseName,
			KnowledgeLabel: knowledge.Label,
			KnowledgeName:  knowledge.Name,

			Kind:  mediaTaskKind(selectedPoint),
			Title: selectedPoint.Title,
		}
		units = append(units, taskUnit{

			Meta: meta,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runMediaTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, taskPrefetch{})
			},
		})
	}

	for _, documentPoint := range documentPoints {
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
		units = append(units, taskUnit{

			Meta: meta,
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

				Kind:  "章节测试",
				Title: title,
			}
			units = append(units, taskUnit{

				Meta: meta,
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
		units = append(units, taskUnit{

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
		units = append(units, taskUnit{

			Meta: meta,
			Run: func(ctx context.Context, worker *workerSession) error {
				return activity.runLiveTask(ctx, worker, meta, *course, knowledge, selectedPoint, classID, courseID, taskPrefetch{})
			},
		})
	}

	micro, err := activity.scanMicroCourseUnits(ctx, course, knowledge, cards, classID, courseID)
	return append(units, micro...), err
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
