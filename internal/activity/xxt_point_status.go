package activity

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

type chapterPointStatus struct {
	ClickCount    int `json:"clickcount"`
	FinishCount   int `json:"finishcount"`
	TotalCount    int `json:"totalcount"`
	OpenLock      int `json:"openlock"`
	UnFinishCount int `json:"unfinishcount"`
}

func fetchChapterPointStatus(ctx context.Context, remoteSession *xuexitongApi.Session, nodes []int, chapters *aggregation.ChapterList, clazzID, userID, cpi, courseID int) (aggregation.ChapterList, error) {
	status, err := xxt.FetchChapterStatus(ctx, remoteSession, xxt.ChapterStatusParams{
		Nodes: nodes, ClassID: clazzID, UserID: userID, CPI: cpi, CourseID: courseID,
	})
	if err != nil {
		return aggregation.ChapterList{}, err
	}

	points, err := decodeChapterPointStatus(status)
	if err != nil {
		return aggregation.ChapterList{}, err
	}
	if err := validateChapterPointStatusCoverage(*chapters, points); err != nil {
		return aggregation.ChapterList{}, err
	}

	applyChapterPointStatus(chapters, points)
	return *chapters, nil
}

func validateChapterPointStatusCoverage(chapters aggregation.ChapterList, points map[string]chapterPointStatus) error {
	missing := 0
	for _, chapter := range chapters.Knowledge {
		if _, ok := points[strconv.Itoa(chapter.ID)]; !ok {
			missing++
		}
	}
	if missing > 0 {
		return fmt.Errorf("章节任务点状态不完整: 缺少 %d/%d 个章节", missing, len(chapters.Knowledge))
	}
	return nil
}

func applyChapterPointStatus(chapters *aggregation.ChapterList, points map[string]chapterPointStatus) {
	for i := range chapters.Knowledge {
		point, ok := points[strconv.Itoa(chapters.Knowledge[i].ID)]
		if !ok {
			continue
		}
		chapters.Knowledge[i].PointTotal = effectivePointTotal(point)
		chapters.Knowledge[i].PointFinished = point.FinishCount
	}
}

func effectivePointTotal(point chapterPointStatus) int {
	total := point.TotalCount
	if counted := point.FinishCount + point.UnFinishCount; counted > total {
		total = counted
	}
	return total
}

func decodeChapterPointStatus(text string) (map[string]chapterPointStatus, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("failed to decode JSON response: %w", err)
	}

	points := make(map[string]chapterPointStatus, len(raw))
	for nodeID, data := range raw {
		point, ok, err := decodeChapterPointStatusValue(data)
		if err != nil {
			return nil, fmt.Errorf("failed to decode JSON response: %w", err)
		}
		if ok {
			points[nodeID] = point
		}
	}
	return points, nil
}

func decodeChapterPointStatusValue(data json.RawMessage) (chapterPointStatus, bool, error) {
	var point chapterPointStatus
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" || trimmed == "" {
		return chapterPointStatus{}, false, nil
	}

	if len(trimmed) > 0 && trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return chapterPointStatus{}, false, err
		}
		text = strings.TrimSpace(text)
		if text == "" || text == "null" {
			return chapterPointStatus{}, false, nil
		}
		if !strings.HasPrefix(text, "{") {
			return chapterPointStatus{}, false, nil
		}
		if err := json.Unmarshal([]byte(text), &point); err != nil {
			return chapterPointStatus{}, false, nil
		}
		return point, true, nil
	}

	if err := json.Unmarshal(data, &point); err != nil {
		return chapterPointStatus{}, false, err
	}
	return point, true, nil
}
