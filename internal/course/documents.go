package course

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"golang.org/x/net/html"
)

const (
	chapterCardRetryCount = 5
)

var chapterFetchCardsForDocuments = fetchChapterCardsContext
var chapterCardRetryDelay = 250 * time.Millisecond

func collectXXTDocumentsConcurrent(ctx context.Context, acquire func(context.Context) (*xuexitongApi.Session, error), course *aggregation.Course, chapters aggregation.ChapterList, nodes []int, courseID int) ([]Document, []TaskPoint, int, error, bool) {
	if course == nil || len(chapters.Knowledge) == 0 || len(nodes) == 0 {
		return []Document{}, []TaskPoint{}, 0, nil, false
	}
	type chapterResult struct {
		index int
		cards []aggregation.Card
		err   error
	}
	jobs := make(chan int, len(nodes))
	results := make(chan chapterResult, len(nodes))
	workerCount := len(nodes)
	if workerCount > 4 {
		workerCount = 4
	}
	var workers sync.WaitGroup
	for range workerCount {
		workers.Add(1)
		go func() {
			defer workers.Done()
			var cache *xuexitongApi.Session
			for index := range jobs {
				if err := ctx.Err(); err != nil {
					results <- chapterResult{index: index, err: err}
					continue
				}
				cards, fetchErr := cachedChapterCards(ctx, nodes[index], func(callCtx context.Context) ([]aggregation.Card, error) {
					return fetchChapterCardsWithRetry(callCtx, acquire, &cache, nodes, index, courseID)
				})
				results <- chapterResult{index: index, cards: cards, err: fetchErr}
			}
		}()
	}
	for index := range nodes {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	close(results)

	documents := make([]Document, 0)
	taskPoints := make([]TaskPoint, 0)
	seen := map[string]struct{}{}
	readTaskPoints := map[string]struct{}{}
	var firstErr error
	incomplete := false
	chapterResults := make([]chapterResult, len(nodes))
	for result := range results {
		chapterResults[result.index] = result
	}
	for _, result := range chapterResults {
		if result.err != nil {
			incomplete = true
			if firstErr == nil {
				firstErr = result.err
			}
			continue
		}
		if result.index >= len(chapters.Knowledge) {
			continue
		}
		chapter := chapters.Knowledge[result.index]
		for cardIndex, card := range result.cards {
			root := parseCardDescription(card.Description)
			if root == nil {
				continue
			}
			collectReadTaskPointKeysFromRoot(card, cardIndex, root, readTaskPoints)
			taskPoints = append(taskPoints, taskPointsFromCardRoot(root, course.Key, card, chapter, cardIndex)...)
			for _, doc := range documentsFromCardRoot(root, chapter) {
				if doc.ObjectID == "" {
					continue
				}
				if _, ok := seen[doc.ObjectID]; ok {
					continue
				}
				seen[doc.ObjectID] = struct{}{}
				documents = append(documents, doc)
			}
		}
	}
	if firstErr != nil && len(documents) == 0 {
		return documents, taskPoints, len(readTaskPoints), firstErr, incomplete
	}
	return documents, taskPoints, len(readTaskPoints), nil, incomplete
}

func fetchChapterCardsWithRetry(ctx context.Context, acquire func(context.Context) (*xuexitongApi.Session, error), cache **xuexitongApi.Session, nodes []int, index int, courseID int) ([]aggregation.Card, error) {
	var lastErr error
	for attempt := 0; attempt <= chapterCardRetryCount; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if attempt > 0 && chapterCardRetryDelay > 0 {
			timer := time.NewTimer(chapterCardRetryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		if *cache == nil {
			var err error
			*cache, err = acquire(ctx)
			if err != nil {
				lastErr = err
				if !retryableChapterCardsError(err) {
					return nil, err
				}
				continue
			}
		}
		cards, err := chapterFetchCardsForDocuments(ctx, *cache, nodes, index, courseID)
		if err == nil {
			return cards, nil
		}
		lastErr = err
		*cache = nil
		if !retryableChapterCardsError(err) {
			return nil, err
		}
	}
	return nil, lastErr
}

func retryableChapterCardsError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var responseErr *chapterCardsHTTPError
	if errors.As(err, &responseErr) {
		return responseErr.StatusCode == http.StatusAccepted || responseErr.StatusCode == http.StatusRequestTimeout || responseErr.StatusCode >= http.StatusInternalServerError
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, xxt.ErrRemoteBusy)
}

func collectReadTaskPointKeysFromRoot(card aggregation.Card, cardIndex int, root *html.Node, keys map[string]struct{}) {
	iframeIndex := 0
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "iframe" {
			currentIndex := iframeIndex
			iframeIndex++
			if strings.EqualFold(attrValue(node, "module"), "insertreadV2") {
				var data map[string]any
				_ = json.Unmarshal([]byte(attrValue(node, "data")), &data)
				jobID := firstNonEmpty(documentString(data["_jobid"]), documentString(data["jobid"]))
				if jobID != "" {
					keys[strings.Join([]string{strconv.Itoa(card.KnowledgeID), strconv.Itoa(cardIndex), jobID}, ":")] = struct{}{}
				} else {
					keys[strings.Join([]string{strconv.Itoa(card.KnowledgeID), strconv.Itoa(cardIndex), strconv.Itoa(currentIndex)}, ":")] = struct{}{}
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
}

func parseCardDescription(description string) *html.Node {
	if strings.TrimSpace(description) == "" {
		return nil
	}
	root, err := html.Parse(strings.NewReader(description))
	if err != nil {
		return nil
	}
	return root
}

func documentsFromCardRoot(root *html.Node, chapter aggregation.KnowledgeItem) []Document {
	var documents []Document
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "iframe" {
			if doc, ok := documentFromIframe(n, chapter); ok {
				documents = append(documents, doc)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return documents
}

func documentFromIframe(n *html.Node, chapter aggregation.KnowledgeItem) (Document, bool) {
	dataText := strings.TrimSpace(attrValue(n, "data"))
	if dataText == "" {
		return Document{}, false
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(dataText), &data); err != nil {
		return Document{}, false
	}
	property := data
	if nested, ok := data["property"].(map[string]any); ok {
		property = nested
	}
	name := firstNonEmpty(
		documentString(property["name"]),
		documentString(property["filename"]),
		documentString(property["title"]),
		documentString(property["bookname"]),
		documentString(data["name"]),
		documentString(data["title"]),
	)
	extension := normalizeDocumentExtension(firstNonEmpty(
		documentString(property["type"]),
		documentString(property["extension"]),
		documentString(data["type"]),
		documentString(data["extension"]),
		filepath.Ext(name),
	))
	docType, ok := supportedDocumentType(extension)
	if !ok {
		return Document{}, false
	}
	objectID := firstNonEmpty(
		documentString(property["objectid"]),
		documentString(property["objectId"]),
		documentString(data["objectid"]),
		documentString(data["objectId"]),
	)
	if objectID == "" {
		return Document{}, false
	}
	if name == "" {
		name = objectID + extension
	}
	return Document{
		Name:         name,
		Type:         docType,
		Extension:    strings.TrimPrefix(extension, "."),
		Size:         documentInt64(firstNonEmptyValue(property["size"], data["size"])),
		ChapterID:    chapter.ID,
		ChapterLabel: chapter.Label,
		ChapterName:  chapter.Name,
		ObjectID:     objectID,
	}, true
}

func normalizeDocumentExtension(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	if !strings.HasPrefix(value, ".") {
		value = "." + value
	}
	return value
}

func supportedDocumentType(extension string) (string, bool) {
	switch extension {
	case ".doc", ".docx":
		return "word", true
	case ".ppt", ".pptx":
		return "ppt", true
	case ".pdf":
		return "pdf", true
	default:
		return "", false
	}
}

func documentString(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case fmt.Stringer:
		return strings.TrimSpace(v.String())
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

func documentInt64(value any) int64 {
	switch v := value.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	default:
		return 0
	}
}

func firstNonEmptyValue(values ...any) any {
	for _, value := range values {
		if documentString(value) != "" || documentInt64(value) != 0 {
			return value
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func attrValue(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
