package course

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"strconv"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type courseChapterPointStatus struct {
	FinishCount   int `json:"finishcount"`
	TotalCount    int `json:"totalcount"`
	OpenLock      int `json:"openlock"`
	UnFinishCount int `json:"unfinishcount"`
}

func fetchChapterStats(ctx context.Context, cache *xuexitongApi.Session, nodes []int, chapters aggregation.ChapterList, clazzID, userID, cpi, courseID int) (aggregation.ChapterList, BlockedStats, error) {
	status, err := xxt.FetchChapterStatus(ctx, cache, xxt.ChapterStatusParams{
		Nodes: nodes, ClassID: clazzID, UserID: userID, CPI: cpi, CourseID: courseID,
	})
	if err != nil {
		return chapters, BlockedStats{}, err
	}
	points, err := decodeCourseChapterPointStatus(status)
	if err != nil {
		return chapters, BlockedStats{}, err
	}
	for index := range chapters.Knowledge {
		point, ok := points[strconv.Itoa(chapters.Knowledge[index].ID)]
		if !ok {
			continue
		}
		chapters.Knowledge[index].PointTotal = effectiveCoursePointTotal(point)
		chapters.Knowledge[index].PointFinished = point.FinishCount
	}
	return chapters, summarizeBlockedChapterPoints(chapters, points), nil
}

func summarizeBlockedChapterPoints(chapters aggregation.ChapterList, points map[string]courseChapterPointStatus) BlockedStats {
	stats := BlockedStats{}
	for _, item := range chapters.Knowledge {
		point, ok := points[strconv.Itoa(item.ID)]
		if !ok && item.Status != "close" {
			continue
		}
		if item.Status != "close" && point.OpenLock <= 0 {
			continue
		}
		stats.ChapterCount++
		remaining := item.PointTotal - item.PointFinished
		if ok {
			remaining = point.UnFinishCount
			if remaining == 0 {
				remaining = effectiveCoursePointTotal(point) - point.FinishCount
			}
		}
		if remaining > 0 {
			stats.PointCount += remaining
		}
	}
	return stats
}

func effectiveCoursePointTotal(point courseChapterPointStatus) int {
	total := point.TotalCount
	if counted := point.FinishCount + point.UnFinishCount; counted > total {
		total = counted
	}
	return total
}

func decodeCourseChapterPointStatus(text string) (map[string]courseChapterPointStatus, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("failed to decode JSON response: %w", err)
	}

	points := make(map[string]courseChapterPointStatus, len(raw))
	for nodeID, data := range raw {
		point, ok, err := decodeCourseChapterPointStatusValue(data)
		if err != nil {
			return nil, fmt.Errorf("failed to decode JSON response: %w", err)
		}
		if ok {
			points[nodeID] = point
		}
	}
	return points, nil
}

func decodeCourseChapterPointStatusValue(data json.RawMessage) (courseChapterPointStatus, bool, error) {
	var point courseChapterPointStatus
	if strings.TrimSpace(string(data)) == "null" {
		return courseChapterPointStatus{}, false, nil
	}
	if err := json.Unmarshal(data, &point); err == nil {
		return point, true, nil
	}

	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return courseChapterPointStatus{}, false, err
	}
	text = strings.TrimSpace(text)
	if text == "" || text == "null" || !strings.HasPrefix(text, "{") {
		return courseChapterPointStatus{}, false, nil
	}
	if err := json.Unmarshal([]byte(text), &point); err != nil {
		return courseChapterPointStatus{}, false, nil
	}
	return point, true, nil
}
