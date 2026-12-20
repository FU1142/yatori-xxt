package api

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"io"
	"net/http"
	"strings"
	"testing"
)

func workQuestionForTest() WorkAnswer {
	return WorkAnswer{CourseId: "course", ClassId: "class", WordId: "work", AnswerId: "record", QuestionId: "question", Index: "3", Enc: "page-enc", EncWork: "work-enc", WorkTimesEnc: "time-enc", Referer: "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doHomeWork", SaveURL: "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doNormalHomeWorkSubmit?token=page-token", QuestionTypeCode: "0", Question: question.Question{Options: []string{"甲", "乙"}, Answers: []string{"乙"}}}
}
func TestWorkQuestionSaveAndSubmitContract(t *testing.T) {
	for _, temporary := range []bool{true, false} {
		calls := 0
		withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != "POST" || req.URL.Path != "/mooc-ans/work/phone/doNormalHomeWorkSubmit" || req.URL.Query().Get("token") != "page-token" || req.Header.Get("Referer") == "" {
				t.Fatalf("request=%v", req)
			}
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"workRelationAnswerId": "record", "questionId": "question", "index": "3", "enc": "page-enc", "encWork": "work-enc", "workTimesEnc": "time-enc", "answerquestion": "B"} {
				if req.PostForm.Get(k) != v {
					t.Fatalf("%s=%q", k, req.PostForm.Get(k))
				}
			}
			if (req.PostForm.Get("tempSave") == "true") != temporary {
				t.Fatal("incorrect save strategy")
			}
			return responseWithBody(200, `{"status":true}`), nil
		})
		q := workQuestionForTest()
		_, err := (&Session{}).SaveWorkAnswerContext(context.Background(), &q, temporary)
		if err != nil || calls != 1 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
	}
}
func TestWorkQuestionUnknownWriteNeverRetriesOrRedirects(t *testing.T) {
	for _, mode := range []string{"network", "redirect", "read"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
				calls++
				switch mode {
				case "network":
					return nil, errors.New("lost response")
				case "redirect":
					r := responseWithBody(302, "moved")
					r.Header.Set("Location", "/captcha")
					return r, nil
				default:
					r := responseWithBody(200, "")
					r.Body = io.NopCloser(&workBrokenReader{})
					return r, nil
				}
			})
			q := workQuestionForTest()
			_, err := (&Session{}).SaveWorkAnswerContext(context.Background(), &q, true)
			if !errors.Is(err, ErrRemoteWriteOutcomeUnknown) || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}

type workBrokenReader struct{}

func (*workBrokenReader) Read([]byte) (int, error) { return 0, errors.New("broken stream") }
func TestWorkQuestionRejectsMissingPageContext(t *testing.T) {
	withRequestTransport(t, func(*http.Request) (*http.Response, error) { t.Fatal("invalid write reached network"); return nil, nil })
	for _, edit := range []func(*WorkAnswer){func(q *WorkAnswer) { q.AnswerId = "" }, func(q *WorkAnswer) { q.EncWork = "" }, func(q *WorkAnswer) { q.Question.Answers = nil }, func(q *WorkAnswer) { q.QuestionTypeCode = "99" }, func(q *WorkAnswer) { q.SaveURL = "https://evil.example/save" }} {
		q := workQuestionForTest()
		edit(&q)
		if _, err := (&Session{}).SaveWorkAnswerContext(context.Background(), &q, true); err == nil || strings.Contains(err.Error(), "远端写入结果待确认") {
			t.Fatalf("err=%v", err)
		}
	}
}

func TestWorkQuestionCaptchaRedirectPreservesCookiesAndIsTyped(t *testing.T) {
	calls := 0
	withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost {
			t.Fatalf("method=%s", req.Method)
		}
		response := responseWithBody(http.StatusFound, "")
		response.Header.Set("Location", "https://mooc1-api.chaoxing.com/antispiderShowVerify.ac")
		response.Header.Add("Set-Cookie", "captcha-session=challenge; Path=/")
		return response, nil
	})
	cache := &Session{}
	_, err := cache.SaveWorkAnswerContext(context.Background(), func() *WorkAnswer { q := workQuestionForTest(); return &q }(), true)
	if !errors.Is(err, ErrImageCaptchaRequired) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	found := false
	for _, cookie := range cache.GetCookies() {
		if cookie.Name == "captcha-session" && cookie.Value == "challenge" {
			found = true
		}
	}
	if !found {
		t.Fatal("challenge response cookie was not retained")
	}
}
