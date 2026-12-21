package course

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"golang.org/x/net/html"
)

func taskPointsFromCardRoot(root *html.Node, classID string, card aggregation.Card, chapter aggregation.KnowledgeItem, cardIndex int) []TaskPoint {
	points := make([]TaskPoint, 0)
	iframeIndex := 0
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "iframe" {
			module := strings.TrimSpace(attrValue(node, "module"))
			if module != "" {
				points = append(points, taskPointFromIframe(node, classID, card, chapter, cardIndex, iframeIndex, module))
			}
			iframeIndex++
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return points
}

func taskPointFromIframe(node *html.Node, classID string, card aggregation.Card, chapter aggregation.KnowledgeItem, cardIndex int, iframeIndex int, module string) TaskPoint {
	data := map[string]any{}
	_ = json.Unmarshal([]byte(attrValue(node, "data")), &data)
	property := data
	if nested, ok := data["property"].(map[string]any); ok {
		property = nested
	}

	jobID := aggregation.FirstNonEmpty(
		documentString(data["_jobid"]),
		documentString(data["jobid"]),
		documentString(property["_jobid"]),
		documentString(property["jobid"]),
	)
	objectID := aggregation.FirstNonEmpty(
		documentString(property["objectid"]),
		documentString(property["objectId"]),
		documentString(data["objectid"]),
		documentString(data["objectId"]),
	)
	kind := taskPointKind(module)
	externalID := jobID
	if kind == "chapter_test" {
		externalID = aggregation.FirstNonEmpty(
			documentString(property["workid"]),
			documentString(property["workId"]),
			documentString(data["workid"]),
			documentString(data["workId"]),
			jobID,
		)
	}
	title := aggregation.FirstNonEmpty(
		documentString(property["name"]),
		documentString(property["title"]),
		documentString(property["filename"]),
		documentString(property["bookname"]),
		documentString(data["name"]),
		documentString(data["title"]),
		card.Title,
	)
	title = decodeTaskPointTitle(title)
	isTaskPoint := jobID != "" || taskPointBool(data, "isjob", "isJob") || taskPointBool(property, "isjob", "isJob") || taskPointModuleAlwaysCounts(module)

	point := TaskPoint{
		ID:           TaskPointID(classID, kind, chapter.ID, cardIndex, objectID, externalID, title),
		Kind:         kind,
		Module:       module,
		Title:        title,
		ChapterID:    chapter.ID,
		ChapterLabel: chapter.Label,
		ChapterName:  chapter.Name,
		CardIndex:    cardIndex,
		IframeIndex:  iframeIndex,
		IsTaskPoint:  isTaskPoint,
		Completed:    taskPointCompletion(data, property),
	}
	point.Runnable = TaskPointRunnable(point)
	return point
}

func decodeTaskPointTitle(title string) string {
	if !strings.Contains(title, "%") {
		return title
	}
	decoded, err := url.QueryUnescape(title)
	if err != nil {
		return title
	}
	return decoded
}

func taskPointKind(module string) string {
	switch strings.ToLower(module) {
	case "insertvideo", "video":
		return "video"
	case "insertaudio", "audio":
		return "audio"
	case "work", "insertwork":
		return "chapter_test"
	case "insertdoc", "document", "insertbook", "downloadfile":
		return "document"
	case "insertreadv2":
		return "reading"
	case "hyperlink":
		return "hyperlink"
	case "insertlive", "live":
		return "live"
	case "insertbbs", "bbs":
		return "discussion"
	case "insertmicrocourse":
		return "microcourse"
	default:
		return "other"
	}
}

func taskPointModuleAlwaysCounts(module string) bool {
	switch strings.ToLower(module) {
	case "work", "insertwork", "insertreadv2":
		return true
	default:
		return false
	}
}

func taskPointCompletion(data map[string]any, property map[string]any) *bool {
	for _, source := range []map[string]any{data, property} {
		for _, key := range []string{"isPassed", "ispassed", "completed", "jobFinished", "jobfinished", "read"} {
			if value, ok := source[key]; ok {
				if parsed, valid := parseTaskPointBool(value); valid {
					return &parsed
				}
			}
		}
	}
	return nil
}

func taskPointBool(data map[string]any, keys ...string) bool {
	for _, key := range keys {
		if value, ok := data[key]; ok {
			if parsed, valid := parseTaskPointBool(value); valid && parsed {
				return true
			}
		}
	}
	return false
}

func parseTaskPointBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case float64:
		return typed != 0, true
	case json.Number:
		number, err := typed.Int64()
		return number != 0, err == nil
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "finished", "passed":
			return true, true
		case "0", "false", "no", "unfinished", "unpassed":
			return false, true
		}
	}
	return false, false
}
