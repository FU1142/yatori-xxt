package xxt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

const (
	defaultEndpoint                 = "https://mooc1-api.chaoxing.com/job/myjobsnodesmap"
	maxResponseBytes                = 2 << 20
	requestTimeout                  = 15 * time.Second
	requestMaxAttempts              = 3
	requestRetryDelay               = 500 * time.Millisecond
	ChapterStatusKindNetwork        = "network"
	ChapterStatusKindResponseTooBig = "response_too_large"
	ChapterStatusKindHTTPStatus     = "http_status"
	ChapterStatusKindUnexpectedBody = "unexpected_body"
	ChapterStatusKindIncompleteMap  = "incomplete_map"
)

type ChapterStatusParams struct {
	Nodes    []int
	ClassID  int
	UserID   int
	CPI      int
	CourseID int
}

type ChapterStatusFailure struct {
	Kind              string
	StatusCode        int
	ContentType       string
	BodyBytes         int
	RawBody           string
	BodyLimitExceeded bool
	BodySHA256        string
	Shape             string
	TopLevelKeys      []string
	ScalarSummary     string
	BusinessMsg       string
	MatchedNodes      int
	TotalNodes        int
	Retryable         bool
	Cause             error
}

func (e *ChapterStatusFailure) Error() string {
	if e == nil {
		return "章节状态接口异常"
	}
	parts := []string{
		"kind=" + valueOrDash(e.Kind),
		"http=" + strconv.Itoa(e.StatusCode),
		"content_type=" + valueOrDash(e.ContentType),
		"body_bytes=" + strconv.Itoa(e.BodyBytes),
		"body_limit_exceeded=" + strconv.FormatBool(e.BodyLimitExceeded),
		"body_sha256=" + valueOrDash(e.BodySHA256),
		"shape=" + valueOrDash(e.Shape),
		fmt.Sprintf("matched=%d/%d", e.MatchedNodes, e.TotalNodes),
		"keys=" + listOrDash(e.TopLevelKeys),
	}
	if e.ScalarSummary != "" {
		parts = append(parts, e.ScalarSummary)
	}
	if e.BusinessMsg != "" {
		parts = append(parts, "msg="+quoteSummary(e.BusinessMsg))
	}
	parts = append(parts, "retryable="+strconv.FormatBool(e.Retryable))
	if e.Cause != nil {
		parts = append(parts, "cause="+e.Cause.Error())
	}
	parts = append(parts, "body="+e.RawBody)
	return "章节状态接口异常: " + strings.Join(parts, " ")
}

func (e *ChapterStatusFailure) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func FetchChapterStatus(ctx context.Context, cache *xxtapi.Session, ChapterStatusParams ChapterStatusParams) (string, error) {
	if cache == nil {
		return "", &ChapterStatusFailure{Kind: ChapterStatusKindNetwork, TotalNodes: len(ChapterStatusParams.Nodes), Cause: errors.New("学习通会话为空")}
	}
	client := &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: requestTimeout}
	return fetchWithRetry(ctx, client, defaultEndpoint, cache, ChapterStatusParams, requestMaxAttempts, requestRetryDelay)
}

func fetchWithRetry(ctx context.Context, client *http.Client, endpoint string, cache *xxtapi.Session, ChapterStatusParams ChapterStatusParams, attempts int, delay time.Duration) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if attempts < 1 {
		attempts = 1
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		body, err := fetchFrom(ctx, client, endpoint, cache, ChapterStatusParams)
		if err == nil {
			return body, nil
		}
		lastErr = err
		log.Printf("章节状态请求失败: endpoint=%s course=%d class=%d user=%d cpi=%d nodes=%v attempt=%d/%d error=%v", endpoint, ChapterStatusParams.CourseID, ChapterStatusParams.ClassID, ChapterStatusParams.UserID, ChapterStatusParams.CPI, ChapterStatusParams.Nodes, attempt, attempts, err)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		var ChapterStatusFailure *ChapterStatusFailure
		if !errors.As(err, &ChapterStatusFailure) || !ChapterStatusFailure.Retryable || attempt == attempts {
			return "", err
		}
		if !waitForRetry(ctx, delay) {
			return "", ctx.Err()
		}
	}
	return "", lastErr
}

func waitForRetry(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func fetchFrom(ctx context.Context, client *http.Client, endpoint string, cache *xxtapi.Session, ChapterStatusParams ChapterStatusParams) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	values := url.Values{
		"view":     {"json"},
		"nodes":    {joinInts(ChapterStatusParams.Nodes)},
		"clazzid":  {strconv.Itoa(ChapterStatusParams.ClassID)},
		"time":     {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"userid":   {strconv.Itoa(ChapterStatusParams.UserID)},
		"cpi":      {strconv.Itoa(ChapterStatusParams.CPI)},
		"courseid": {strconv.Itoa(ChapterStatusParams.CourseID)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return "", &ChapterStatusFailure{Kind: ChapterStatusKindNetwork, TotalNodes: len(ChapterStatusParams.Nodes), Cause: err}
	}
	req.Header.Set("User-Agent", xxtapi.GetUA("mobile"))
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cache.GetCookies() {
		if cookie != nil {
			req.AddCookie(cookie)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", &ChapterStatusFailure{Kind: ChapterStatusKindNetwork, TotalNodes: len(ChapterStatusParams.Nodes), Retryable: true, Cause: err}
	}
	defer resp.Body.Close()
	mergeResponseCookies(cache, resp.Cookies())
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if readErr != nil {
		meta := &ChapterStatusFailure{
			Kind:              ChapterStatusKindNetwork,
			TotalNodes:        len(ChapterStatusParams.Nodes),
			Retryable:         true,
			Cause:             readErr,
			StatusCode:        resp.StatusCode,
			BodyBytes:         len(body),
			RawBody:           string(body),
			BodyLimitExceeded: len(body) > maxResponseBytes,
		}
		return "", meta
	}
	meta := inspectBody(body, ChapterStatusParams.Nodes)
	meta.StatusCode = resp.StatusCode
	meta.ContentType = normalizeContentType(resp.Header.Get("Content-Type"))
	meta.BodyLimitExceeded = len(body) > maxResponseBytes
	if len(body) > maxResponseBytes {
		meta.Kind = ChapterStatusKindResponseTooBig
		meta.Retryable = true
		return "", meta
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		meta.Kind = ChapterStatusKindHTTPStatus
		meta.Retryable = retryableStatus(resp.StatusCode)
		return "", meta
	}
	if meta.Shape != "json_object" {
		meta.Kind = ChapterStatusKindUnexpectedBody
		meta.Retryable = true
		return "", meta
	}
	if meta.MatchedNodes != meta.TotalNodes {
		meta.Kind = ChapterStatusKindIncompleteMap
		meta.Retryable = true
		return "", meta
	}
	return string(body), nil
}

func inspectBody(body []byte, nodes []int) *ChapterStatusFailure {
	digest := sha256.Sum256(body)
	ChapterStatusFailure := &ChapterStatusFailure{
		BodyBytes:    len(body),
		RawBody:      string(body),
		BodySHA256:   hex.EncodeToString(digest[:6]),
		TotalNodes:   len(nodes),
		TopLevelKeys: []string{},
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		ChapterStatusFailure.Shape = "empty"
		return ChapterStatusFailure
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "<!doctype html") || strings.HasPrefix(strings.ToLower(trimmed), "<html") {
		ChapterStatusFailure.Shape = "html"
		return ChapterStatusFailure
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		ChapterStatusFailure.Shape = "invalid_json"
		ChapterStatusFailure.Cause = err
		return ChapterStatusFailure
	}
	object, ok := value.(map[string]any)
	if !ok {
		ChapterStatusFailure.Shape = jsonShape(value)
		return ChapterStatusFailure
	}
	ChapterStatusFailure.Shape = "json_object"
	ChapterStatusFailure.TopLevelKeys = sortedKeys(object)
	ChapterStatusFailure.ScalarSummary = scalarSummary(object)
	if message, ok := object["msg"].(string); ok {
		ChapterStatusFailure.BusinessMsg = safeBusinessMessage(message)
	}
	for _, node := range nodes {
		if usablePointValue(object[strconv.Itoa(node)]) {
			ChapterStatusFailure.MatchedNodes++
		}
	}
	return ChapterStatusFailure
}

func safeBusinessMessage(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > 160 {
		value = string(runes[:160]) + "..."
	}
	return value
}

func quoteSummary(value string) string {
	return strconv.Quote(value)
}

func usablePointValue(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		return true
	case string:
		var object map[string]any
		return json.Unmarshal([]byte(strings.TrimSpace(typed)), &object) == nil && object != nil
	default:
		return false
	}
}

func scalarSummary(object map[string]any) string {
	parts := make([]string, 0, 4)
	for _, key := range []string{"code", "result", "status", "success"} {
		value, ok := object[key]
		if !ok {
			continue
		}
		switch value.(type) {
		case bool, float64:
			parts = append(parts, key+"="+fmt.Sprint(value))
		}
	}
	return strings.Join(parts, " ")
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	numericKeys := 0
	for key := range object {
		if _, err := strconv.Atoi(key); err == nil {
			numericKeys++
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) > 12 {
		keys = append(keys[:12], "...")
	}
	if numericKeys > 0 {
		keys = append(keys, fmt.Sprintf("numeric_keys:%d", numericKeys))
	}
	return keys
}

func jsonShape(value any) string {
	switch value.(type) {
	case []any:
		return "json_array"
	case string:
		return "json_string"
	case float64:
		return "json_number"
	case bool:
		return "json_boolean"
	case nil:
		return "json_null"
	default:
		return "json_unknown"
	}
}

func retryableStatus(status int) bool {
	return status == http.StatusForbidden || status == http.StatusRequestTimeout || status == http.StatusTooEarly || status == http.StatusTooManyRequests || status >= 500
}

func normalizeContentType(value string) string {
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = value[:index]
	}
	return strings.ToLower(strings.TrimSpace(value))
}

func joinInts(values []int) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = strconv.Itoa(value)
	}
	return strings.Join(parts, ",")
}

func valueOrDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func listOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ",")
}
