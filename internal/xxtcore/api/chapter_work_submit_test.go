package api

import (
	"context"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func chapterSubmissionPaper() Question {
	return Question{
		CourseId: "course", ClassId: "class", Cpi: "cpi", Knowledgeid: "knowledge", JobId: "job",
		WorkAnswerId: "record", AnswerId: "answer-record", WorkRelationId: "relation", Enc_work: "token", Api: "1", FullScore: "100", OldWorkId: "original-work",
		TotalQuestionNum: "18d912d591ab3760c2aeef0b63a7f323", AnswerWQBID: "3,1,2,4,5,6,8,11,12",
		SubmitURL:    "/mooc-ans/work/addStudentWorkNew?originJobId=origin&tempsave=1",
		SubmitFields: map[string][]string{"workTimesEnc": {"page-time"}, "uploadEnc": {"page-upload"}, "answer4": {"stale-answer"}},
		Choice: []ChoiceQue{
			{Qid: "1", Type: question.SingleChoice, Options: map[string]string{"A": "甲", "B": "乙"}, Answers: []string{"乙"}},
			{Qid: "12", Type: question.MultipleChoice, Options: map[string]string{"A": "甲", "B": "乙"}, Answers: []string{"乙", "甲"}},
		},
		Judge: []JudgeQue{{Qid: "3", Answers: []string{"错误"}}}, Fill: []FillQue{{Qid: "2", OpFromAnswer: []string{"空一", "空二"}}},
		Short:           []ShortQue{{Qid: "4", OpFromAnswer: map[string][]string{"简答": {"简答答案"}}}},
		TermExplanation: []TermExplanationQue{{Qid: "5", OpFromAnswer: map[string][]string{"名词解释": {"解释答案"}}}},
		Essay:           []EssayQue{{Qid: "6", OpFromAnswer: map[string][]string{"论述": {"论述答案"}}}},
		Other:           []OtherQue{{Qid: "8", OpFromAnswer: map[string][]string{"回复": {"其它答案"}}}},
		Matching:        []MatchingQue{{Qid: "11", Options: []string{"左项"}, Selects: []string{"右甲", "右乙"}, Answers: []string{"左项->右乙"}}},
	}
}

func TestChapterWorkSubmitAndSaveRetainMobileFormContract(t *testing.T) {
	for _, temporary := range []bool{false, true} {
		t.Run(fmt.Sprint(temporary), func(t *testing.T) {
			paper := chapterSubmissionPaper()
			calls := 0
			withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodPost || req.URL.Host != "mooc1-api.chaoxing.com" || req.URL.Path != "/mooc-ans/work/addStudentWorkNew" {
					t.Fatalf("request=%s %s", req.Method, req.URL)
				}
				query := req.URL.Query()
				if query.Get("originJobId") != "origin" || query.Get("totalQuestionNum") != paper.TotalQuestionNum || query.Get("workAnswerId") != "record" || query.Get("ua") != "pc" || query.Has("tempsave") != temporary {
					t.Fatalf("query=%v", query)
				}
				if err := req.ParseForm(); err != nil {
					t.Fatal(err)
				}
				want := url.Values{
					"pyFlag": {""}, "courseId": {"course"}, "classId": {"class"}, "api": {"1"}, "workAnswerId": {"record"}, "answerId": {"answer-record"},
					"totalQuestionNum": {paper.TotalQuestionNum}, "fullScore": {"100"}, "knowledgeid": {"knowledge"}, "oldSchoolId": {""}, "oldWorkId": {"original-work"}, "jobid": {"job"},
					"workRelationId": {"relation"}, "enc_work": {"token"}, "userId": {"course-user"}, "cpi": {"cpi"}, "workTimesEnc": {"page-time"}, "uploadEnc": {"page-upload"},
					"answerwqbid": {paper.AnswerWQBID}, "answertype1": {"0"}, "answer1": {"B"}, "answertype12": {"1"}, "answer12": {"AB"},
					"answertype3": {"3"}, "answer3": {"false"}, "answertype2": {"2"}, "tiankongsize2": {"2"}, "answer21": {"空一"}, "answer22": {"空二"},
					"answertype4": {"4"}, "answer4": {"简答答案"}, "answertype5": {"5"}, "answer5": {"解释答案"}, "answertype6": {"6"}, "answer6": {"论述答案"},
					"answertype8": {"8"}, "answer8": {"其它答案"}, "answertype11": {"11"}, "dept": {"B"}, "answer11": {url.QueryEscape(`[{"name":1,"content":"B"}]`)},
				}
				if temporary {
					want.Set("pyFlag", "1")
				}
				if !reflect.DeepEqual(req.PostForm, want) {
					t.Fatalf("form=%v want=%v", req.PostForm, want)
				}
				return responseWithBody(http.StatusOK, `{"status":true}`), nil
			})
			_, err := (&Session{UserID: "course-user"}).SubmitChapterWorkContext(context.Background(), paper, temporary)
			if err != nil || calls != 1 || paper.SubmitFields["answer4"][0] != "stale-answer" {
				t.Fatalf("calls=%d err=%v original fields=%v", calls, err, paper.SubmitFields)
			}
		})
	}
}

func TestChapterWorkRejectsIncompleteOrUnsafeSubmissionBeforeHTTP(t *testing.T) {
	withRequestTransport(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid paper must not send a request")
		return nil, errors.New("unexpected request")
	})
	for _, tc := range []struct {
		name string
		edit func(*Question)
	}{
		{"missing token", func(p *Question) { p.Enc_work = "" }},
		{"missing raw total", func(p *Question) { p.TotalQuestionNum = "" }},
		{"duplicate order", func(p *Question) { p.AnswerWQBID = "1,1" }},
		{"missing ID", func(p *Question) { p.Choice[0].Qid = "" }},
		{"untrusted action", func(p *Question) { p.SubmitURL = "https://example.com/work/addStudentWorkNew" }},
		{"wrong action", func(p *Question) { p.SubmitURL = "/unrelated" }},
		{"malformed matching", func(p *Question) { p.Matching[0].Answers = []string{"invalid"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paper := chapterSubmissionPaper()
			tc.edit(&paper)
			if _, err := (&Session{}).SubmitChapterWorkContext(context.Background(), paper, false); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestChapterWorkUnknownWriteIsNotRetried(t *testing.T) {
	for _, body := range []string{"connection lost", `<html>upstream failed</html>`} {
		t.Run(body, func(t *testing.T) {
			calls := 0
			withRequestTransport(t, func(*http.Request) (*http.Response, error) {
				calls++
				if body == "connection lost" {
					return nil, errors.New(body)
				}
				return responseWithBody(200, body), nil
			})
			_, err := (&Session{}).SubmitChapterWorkContext(context.Background(), chapterSubmissionPaper(), false)
			if !errors.Is(err, ErrRemoteWriteOutcomeUnknown) || calls != 1 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestChapterWorkCanSaveUnansweredTextWithoutReusingHiddenAnswer(t *testing.T) {
	paper := chapterSubmissionPaper()
	paper.Short[0].OpFromAnswer = map[string][]string{"简答": {}}
	withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if req.PostForm.Has("answer4") || req.PostForm.Get("pyFlag") != "1" || req.URL.Query().Get("tempsave") != "1" {
			t.Fatalf("saved form=%v query=%v", req.PostForm, req.URL.Query())
		}
		return responseWithBody(200, `{"status":true}`), nil
	})
	if _, err := (&Session{}).SubmitChapterWorkContext(context.Background(), paper, true); err != nil {
		t.Fatal(err)
	}
}

func TestChapterWorkJournalEntryRetainsPageTypeWithNumberedAnswers(t *testing.T) {
	paper := chapterSubmissionPaper()
	paper.SubmitFields["answertype2"] = []string{"9"}
	withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if req.PostForm.Get("answertype2") != "9" || req.PostForm.Get("answer21") != "空一" || req.PostForm.Get("answer22") != "空二" || req.PostForm.Get("tiankongsize2") != "2" {
			t.Fatalf("journal form=%v", req.PostForm)
		}
		return responseWithBody(200, `{"status":true}`), nil
	})
	if _, err := (&Session{}).SubmitChapterWorkContext(context.Background(), paper, false); err != nil {
		t.Fatal(err)
	}
}

func TestChapterWorkFallbackIsLimitedToUnavailablePrimaryRoute(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		fallback   bool
	}{
		{"primary works", "paper", 200, false},
		{"permission", `<p class="blankTips">无效的权限,code=2</p>`, 200, true},
		{"missing route", "missing", 404, true},
		{"upstream error", "HTTP 404 inside a 502 response", 502, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					if req.URL.Path != "/android/mworkspecial" {
						t.Fatalf("primary=%s", req.URL)
					}
					return responseWithBody(tc.status, tc.body), nil
				}
				if req.URL.Path != "/mooc-ans/work/phone/work" || req.URL.Query().Get("originJobId") != "job" || req.URL.Query().Get("workId") != "work" || req.URL.Query().Get("knowledgeId") != "101" || req.URL.Query().Get("jobId") != "" {
					t.Fatalf("alternate=%s", req.URL)
				}
				return responseWithBody(200, "alternate paper"), nil
			})
			body, err := (&Session{}).FetchChapterWorkQuestionContext(context.Background(), &WorkPoint{WorkID: "work", JobID: "job", KnowledgeID: 101})
			if tc.fallback {
				if err != nil || body != "alternate paper" || calls != 2 {
					t.Fatalf("body=%s err=%v calls=%d", body, err, calls)
				}
			} else if calls != 1 || (tc.status == 200 && body != "paper") || (tc.status != 200 && err == nil) {
				t.Fatalf("body=%s err=%v calls=%d", body, err, calls)
			}
		})
	}
}

func TestChapterWorkCancelledRequestsStopBeforeNetwork(t *testing.T) {
	withRequestTransport(t, func(*http.Request) (*http.Response, error) { t.Fatal("cancelled request sent"); return nil, nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, fetchErr := (&Session{}).FetchChapterWorkQuestionContext(ctx, &WorkPoint{})
	_, submitErr := (&Session{}).SubmitChapterWorkContext(ctx, chapterSubmissionPaper(), false)
	if !errors.Is(fetchErr, context.Canceled) || !errors.Is(submitErr, context.Canceled) {
		t.Fatalf("fetch=%v submit=%v", fetchErr, submitErr)
	}
}

func TestChapterWorkMissingActionUsesCoreEndpoint(t *testing.T) {
	paper := chapterSubmissionPaper()
	paper.SubmitURL = ""
	target, err := chapterWorkSubmitURL(paper, false)
	if err != nil || !strings.HasPrefix(target, "https://mooc1.chaoxing.com/mooc-ans/work/addStudentWorkNew?") {
		t.Fatalf("target=%s err=%v", target, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func withRequestTransport(t *testing.T, fn func(*http.Request) (*http.Response, error)) {
	t.Helper()
	origNormal := sharedRequestClients.normal.Transport
	origNoRedirect := sharedRequestClients.noRedirect.Transport
	rt := roundTripFunc(fn)
	sharedRequestClients.normal.Transport = rt
	sharedRequestClients.noRedirect.Transport = rt
	t.Cleanup(func() {
		sharedRequestClients.normal.Transport = origNormal
		sharedRequestClients.noRedirect.Transport = origNoRedirect
	})
}

func responseWithBody(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
