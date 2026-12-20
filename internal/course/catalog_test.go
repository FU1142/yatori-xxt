package course

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"net/http"
	"strings"
	"testing"
)

func TestPullJoinedCourseCatalogUsesTeacherClassFlagAndParsesAllChannels(t *testing.T) {
	restoreCourseListFetcher(t, func(_ context.Context, cache *xxtapi.Session) (string, error) {
		if cookie := cache.GetCookies()[0]; cookie.Name != "session" || cookie.Value != "ok" {
			t.Fatalf("session cookie = %#v", cookie)
		}
		return `{
			"result": 1,
			"msg": "获取成功",
			"channelList": [
				{"cpi": 301, "content": {"id": 101, "chatid": "chat-1", "isstart": true, "state": 0, "course": {"data": [{"id": 201, "name": "以智助教", "teacherfactor": "教师甲", "imageurl": "image-1", "courseSquareUrl": "https://example.test/course?courseId=201&classId=101&userId=501"}]}}},
				{"cpi": 302, "content": {"id": 102, "chatid": "chat-2", "isstart": "1", "state": "0", "course": {"data": [{"id": 202, "name": "以智助管", "teacherfactor": "教师乙", "courseSquareUrl": "https://example.test/course?courseId=202&classId=102&userId=501"}]}}},
				{"cpi": 303, "content": {"id": 101, "course": {"data": [{"id": 201, "name": "重复课程", "courseSquareUrl": "https://example.test/course?courseId=201&classId=101&userId=501"}]}}}
			]
		}`, nil
	})
	restoreCourseCompletionStatusFetcher(t, func(context.Context, *xxtapi.Session, string) (string, error) {
		return `{"jobArray":[{"clazzId":101,"jobFinishCount":3,"jobCount":8,"jobRate":37.5},{"clazzId":"102","jobFinishCount":"1","jobCount":"2","jobRate":"50"}]}`, nil
	})
	cache := &xxtapi.Session{UserID: "identity-user"}
	cache.SetCookies([]*http.Cookie{{Name: "session", Value: "ok"}})
	courses, err := pullJoinedCourseCatalogContext(context.Background(), cache)
	if err != nil {
		t.Fatalf("pullJoinedCourseCatalogContext: %v", err)
	}
	if len(courses) != 2 {
		t.Fatalf("courses = %#v, want 2 items", courses)
	}
	if got := courses[0]; got.Key != "101" || got.CourseID != "201" || got.Cpi != 301 || got.CourseName != "以智助教" || got.CourseTeacher != "教师甲" || !got.IsStart || got.JobFinishCount != 3 || got.JobCount != 8 || got.JobRate != 37.5 {
		t.Fatalf("first course = %#v", got)
	}
	if got := courses[1]; got.Key != "102" || got.CourseID != "202" || got.Cpi != 302 || got.CourseName != "以智助管" || !got.IsStart || got.JobFinishCount != 1 || got.JobCount != 2 || got.JobRate != 50 {
		t.Fatalf("second course = %#v", got)
	}
	if cache.UserID != "501" {
		t.Fatalf("cache user ID = %q, want course user ID", cache.UserID)
	}
}

func TestListCoursesMapsRiskControlResponse(t *testing.T) {
	restoreCourseListFetcher(t, func(context.Context, *xxtapi.Session) (string, error) {
		return "", &xxtapi.RemoteError{StatusCode: 202, ContentType: "text/html;charset=UTF-8", BodySummary: `{"error":"invalid_verify"}`}
	})

	_, err := pullJoinedCourseCatalogContext(context.Background(), &xxtapi.Session{})
	if !errors.Is(err, xxt.ErrRiskControl) {
		t.Fatalf("error = %v, want ErrRiskControl", err)
	}
	if !strings.Contains(err.Error(), "HTTP 202") || !strings.Contains(err.Error(), "invalid_verify") {
		t.Fatalf("error = %v, want response metadata", err)
	}
}

func TestListCoursesDoesNotTreatOrdinaryCaptchaTextAsRiskControl(t *testing.T) {
	restoreCourseListFetcher(t, func(context.Context, *xxtapi.Session) (string, error) {
		return `{"result":0,"msg":"请输入验证码后继续"}`, nil
	})

	_, err := pullJoinedCourseCatalogContext(context.Background(), &xxtapi.Session{})
	if errors.Is(err, xxt.ErrRiskControl) {
		t.Fatalf("error = %v, ordinary captcha text must not be classified as risk control", err)
	}
	if !strings.Contains(err.Error(), "请输入验证码") {
		t.Fatalf("error = %v, want upstream message", err)
	}
}

func restoreCourseListFetcher(t *testing.T, fetcher func(context.Context, *xxtapi.Session) (string, error)) {
	t.Helper()
	previous := fetchCourseList
	previousCompletion := fetchCourseCompletionStatus
	fetchCourseList = fetcher
	fetchCourseCompletionStatus = func(context.Context, *xxtapi.Session, string) (string, error) {
		return `{"jobArray":[]}`, nil
	}
	t.Cleanup(func() {
		fetchCourseList = previous
		fetchCourseCompletionStatus = previousCompletion
	})
}

func restoreCourseCompletionStatusFetcher(t *testing.T, fetcher func(context.Context, *xxtapi.Session, string) (string, error)) {
	t.Helper()
	previous := fetchCourseCompletionStatus
	fetchCourseCompletionStatus = fetcher
	t.Cleanup(func() { fetchCourseCompletionStatus = previous })
}
