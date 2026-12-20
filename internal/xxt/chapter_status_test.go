package xxt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func TestFetchFromReturnsCompleteChapterMap(t *testing.T) {
	const responseBody = `{"101":{"totalcount":1},"102":"{\"totalcount\":0}"}`
	requests := make(chan map[string]string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		requests <- map[string]string{"nodes": r.Form.Get("nodes"), "clazzid": r.Form.Get("clazzid")}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responseBody))
	}))
	defer server.Close()

	body, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{
		Nodes: []int{101, 102}, ClassID: 11, UserID: 22, CPI: 33, CourseID: 44,
	})
	if err != nil {
		t.Fatalf("fetchFrom() error = %v", err)
	}
	if body != responseBody {
		t.Fatalf("body = %q", body)
	}
	request := <-requests
	if request["nodes"] != "101,102" || request["clazzid"] != "11" {
		t.Fatalf("request = %#v", request)
	}
}

func TestFetchWithRetryRetriesRetryableFailure(t *testing.T) {
	var logs bytes.Buffer
	previousOutput := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousOutput) })
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "application/json")
		if attempts == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"result":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"101":{"totalcount":1}}`))
	}))
	defer server.Close()

	body, err := fetchWithRetry(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}}, 3, 0)
	if err != nil {
		t.Fatalf("fetchWithRetry() error = %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if !strings.Contains(body, `"101"`) {
		t.Fatalf("body = %q", body)
	}
	for _, want := range []string{"endpoint=" + server.URL, "nodes=[101]", "attempt=1/3", `{"result":false}`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("retry log missing %q: %s", want, logs.String())
		}
	}
}

func TestFetchWithRetryStopsAfterLimit(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"result":false}`))
	}))
	defer server.Close()

	_, err := fetchWithRetry(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}}, 3, 0)
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || !ChapterStatusFailure.Retryable {
		t.Fatalf("fetchWithRetry() error = %T %v", err, err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestFetchFromCapturesHTTPFailureMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"result":false,"msg":"too many requests"}`))
	}))
	defer server.Close()

	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) {
		t.Fatalf("fetchFrom() error = %T %v", err, err)
	}
	if ChapterStatusFailure.Kind != ChapterStatusKindHTTPStatus || ChapterStatusFailure.StatusCode != http.StatusTooManyRequests || !ChapterStatusFailure.Retryable {
		t.Fatalf("ChapterStatusFailure = %+v", ChapterStatusFailure)
	}
	for _, want := range []string{"content_type=application/json", "shape=json_object", "keys=msg,result", "result=false", "body_sha256="} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if !strings.Contains(err.Error(), `msg="too many requests"`) {
		t.Fatalf("error missing business message: %q", err)
	}
}

func TestFetchFromRejectsEmptyChapterMapWithMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101, 102}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) {
		t.Fatalf("fetchFrom() error = %T %v", err, err)
	}
	if ChapterStatusFailure.Kind != ChapterStatusKindIncompleteMap || ChapterStatusFailure.MatchedNodes != 0 || ChapterStatusFailure.TotalNodes != 2 {
		t.Fatalf("ChapterStatusFailure = %+v", ChapterStatusFailure)
	}
	if !strings.Contains(err.Error(), "matched=0/2") {
		t.Fatalf("error = %q", err)
	}
}

func TestFetchFromRejectsHTMLResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><title>blocked</title></html>`))
	}))
	defer server.Close()

	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || ChapterStatusFailure.Kind != ChapterStatusKindUnexpectedBody || ChapterStatusFailure.Shape != "html" {
		t.Fatalf("fetchFrom() error = %T %v", err, err)
	}
	if ChapterStatusFailure.RawBody != `<html><title>blocked</title></html>` || !strings.Contains(err.Error(), ChapterStatusFailure.RawBody) {
		t.Fatalf("error missing HTML: %q", err)
	}
}

func TestFailurePreservesCompleteCause(t *testing.T) {
	cause := errors.New(strings.Repeat("complete cause ", 30) + "\nlast line")
	ChapterStatusFailure := &ChapterStatusFailure{Kind: ChapterStatusKindNetwork, Cause: cause}
	if !strings.Contains(ChapterStatusFailure.Error(), cause.Error()) || !errors.Is(ChapterStatusFailure, cause) {
		t.Fatalf("cause not preserved: %v", ChapterStatusFailure)
	}
}

type chapterRoundTripFunc func(*http.Request) (*http.Response, error)

func (f chapterRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type failingChapterBody struct{}

func (*failingChapterBody) Read(p []byte) (int, error) {
	return copy(p, "partial response"), io.ErrUnexpectedEOF
}
func (*failingChapterBody) Close() error { return nil }

func TestFetchFromPreservesPartialBodyAndReadError(t *testing.T) {
	client := &http.Client{Transport: chapterRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Header: make(http.Header), Body: &failingChapterBody{}, Request: req}, nil
	})}
	_, err := fetchFrom(context.Background(), client, "https://example.test/chapter", &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || !errors.Is(err, io.ErrUnexpectedEOF) || ChapterStatusFailure.RawBody != "partial response" || ChapterStatusFailure.BodyBytes != len("partial response") || !strings.Contains(err.Error(), "partial response") {
		t.Fatalf("partial body not preserved: %v", err)
	}
}

func TestFetchFromMarksResponseLimitWithoutDiscardingReadBody(t *testing.T) {
	responseBody := strings.Repeat("x", maxResponseBytes+10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()
	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || ChapterStatusFailure.Kind != ChapterStatusKindResponseTooBig || !ChapterStatusFailure.BodyLimitExceeded || ChapterStatusFailure.RawBody != responseBody[:maxResponseBytes+1] || !strings.Contains(err.Error(), "body_limit_exceeded=true") {
		t.Fatalf("response limit not preserved: err type=%T", err)
	}
}

func TestFetchFromCapturesBusinessErrorObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":false,"status":0,"msg":"session denied"}`))
	}))
	defer server.Close()

	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || ChapterStatusFailure.Kind != ChapterStatusKindIncompleteMap {
		t.Fatalf("fetchFrom() error = %T %v", err, err)
	}
	for _, want := range []string{"keys=msg,result,status", "result=false", "status=0", `msg="session denied"`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if ChapterStatusFailure.BusinessMsg != "session denied" {
		t.Fatalf("business message = %q", ChapterStatusFailure.BusinessMsg)
	}
	if len(ChapterStatusFailure.BusinessMsg) > 160 {
		t.Fatalf("business message too long: %d", len(ChapterStatusFailure.BusinessMsg))
	}
}

func TestInspectBodyTruncatesBusinessMessage(t *testing.T) {
	ChapterStatusFailure := inspectBody([]byte(`{"msg":"  too   many\nspaces  "}`), nil)
	if ChapterStatusFailure.BusinessMsg != "too many spaces" {
		t.Fatalf("business message = %q", ChapterStatusFailure.BusinessMsg)
	}

	long := strings.Repeat("x", 200)
	ChapterStatusFailure = inspectBody([]byte(`{"msg":"`+long+`"}`), nil)
	if len([]rune(ChapterStatusFailure.BusinessMsg)) != 163 || !strings.HasSuffix(ChapterStatusFailure.BusinessMsg, "...") {
		t.Fatalf("truncated business message = %q", ChapterStatusFailure.BusinessMsg)
	}

	ChapterStatusFailure = inspectBody([]byte(`{"msg":"`+strings.Repeat("风", 200)+`"}`), nil)
	if len([]rune(ChapterStatusFailure.BusinessMsg)) != 163 || !strings.HasSuffix(ChapterStatusFailure.BusinessMsg, "...") {
		t.Fatalf("truncated unicode business message = %q", ChapterStatusFailure.BusinessMsg)
	}
}

func TestFetchFromCapturesMalformedJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"101":`))
	}))
	defer server.Close()

	_, err := fetchFrom(context.Background(), server.Client(), server.URL, &xxtapi.Session{}, ChapterStatusParams{Nodes: []int{101}})
	var ChapterStatusFailure *ChapterStatusFailure
	if !errors.As(err, &ChapterStatusFailure) || ChapterStatusFailure.Kind != ChapterStatusKindUnexpectedBody || ChapterStatusFailure.Shape != "invalid_json" {
		t.Fatalf("fetchFrom() error = %T %v", err, err)
	}
}

func TestMergeResponseCookiesReplacesSameNameAcrossScopes(t *testing.T) {
	cache := &xxtapi.Session{}
	cache.SetCookies([]*http.Cookie{
		{Name: "SESSION", Value: "old", Domain: ".chaoxing.com", Path: "/"},
		{Name: "other", Value: "keep"},
	})

	mergeResponseCookies(cache, []*http.Cookie{{Name: "SESSION", Value: "new"}})

	cookies := cache.GetCookies()
	if len(cookies) != 2 {
		t.Fatalf("cookies = %#v, want two cookies", cookies)
	}
	if cookies[0].Name != "SESSION" || cookies[0].Value != "new" {
		t.Fatalf("session cookie = %#v", cookies[0])
	}
	if cookies[1].Name != "other" || cookies[1].Value != "keep" {
		t.Fatalf("other cookie = %#v", cookies[1])
	}
}
