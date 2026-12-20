package api

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"image"
	"image/jpeg"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestCxKittyExamSaveAndFinalContracts(t *testing.T) {
	for _, final := range []bool{false, true} {
		t.Run(fmt.Sprint(final), func(t *testing.T) {
			withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "mooc1.chaoxing.com" || req.URL.Path != "/exam-ans/exam/test/reVersionSubmitTestNew" || req.Header.Get("User-Agent") != CxKittyUserAgent() {
					t.Fatalf("request=%s", req.URL)
				}
				q := req.URL.Query()
				if q.Get("tempSave") != fmt.Sprint(!final) || q.Has("_csign") || q.Has("origin") || len(q) != 12 {
					t.Fatalf("query=%v", q)
				}
				if err := req.ParseForm(); err != nil {
					t.Fatal(err)
				}
				form := req.PostForm
				if form.Get("enc") != "latest" || form.Get("encRemainTime") != "590" || form.Get("encLastUpdateTime") != "123" || form.Get("enterPageTime") != "123" || form.Get("source") != "0" {
					t.Fatalf("form=%v", form)
				}
				if final {
					if q.Get("qid") != "" || form.Has("questionId") || form.Has("type11") || form.Get("start") != "0" || len(form) != 21 {
						t.Fatalf("final=%v query=%v", form, q)
					}
				} else {
					if q.Get("qid") != "11" || form.Get("start") != "2" || form.Get("answer111") != "甲" || form.Get("answer112") != "乙" || form.Has("answerEditor111") || form.Get("blankNum11") != "1,2," || form.Has("score11") {
						t.Fatalf("save=%v query=%v", form, q)
					}
				}
				return responseWithBody(200, `{"status":"success","data":"124|580|next"}`), nil
			})
			question := &ExamAnswer{CourseId: "course", ClassId: "class", TestPaperId: "paper", TestUserRelationId: "answer", Cpi: "cpi", UserId: "123456", Enc: "latest", EncRemainTime: "590", EncLastUpdateTime: "123", RemainTime: "600"}
			if !final {
				question.QuestionId = "11"
				question.QuestionIndex = 2
				question.QuestionTypeCode = "2"
				question.QuestionTypeStr = "填空题"
				question.Question = qcore.Question{Answers: []string{"甲", "乙"}}
			}
			if _, err := (&Session{}).SaveExamAnswerDetailedContext(context.Background(), question, !final); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCxKittyExamUnknownWriteIsNotRetried(t *testing.T) {
	calls := 0
	withRequestTransport(t, func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("connection lost") })
	_, err := (&Session{}).SaveExamAnswerDetailedContext(context.Background(), &ExamAnswer{CourseId: "course", ClassId: "class", TestPaperId: "paper", TestUserRelationId: "answer", UserId: "123456", Enc: "enc"}, false)
	if !errors.Is(err, ErrRemoteWriteOutcomeUnknown) || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestCxKittyExamFaceUploadsTwiceBeforeComparing(t *testing.T) {
	t.Chdir(t.TempDir())
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	var paths []string
	uploads := 0
	withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		if req.Header.Get("User-Agent") != CxKittyUserAgent() {
			t.Fatalf("UA=%s", req.Header.Get("User-Agent"))
		}
		switch req.URL.Path {
		case "/api/getUserFaceid":
			raw := req.URL.RawQuery
			unsigned := strings.Split(raw, "&inf_enc=")[0]
			hash := md5.Sum([]byte(unsigned + "&DESKey=Z(AfY@XS"))
			if req.URL.Query().Get("inf_enc") != hex.EncodeToString(hash[:]) || req.URL.Query().Get("token") != "4faa8662c59590c6f43ae9fe5b002b42" {
				t.Fatalf("photo query=%s", raw)
			}
			return responseWithBody(200, `{"result":1,"data":{"http":"https://photo.chaoxing.com/photo.jpg","objectid":"archive-must-not-be-used"}}`), nil
		case "/photo.jpg":
			return responseWithBody(200, photo.String()), nil
		case "/api/token/uservalid":
			return responseWithBody(200, `{"result":true,"_token":"upload-token"}`), nil
		case "/upload":
			uploads++
			if req.URL.Query().Get("_token") != "upload-token" || req.URL.Query().Get("puid") != "123456" || req.URL.Query().Get("uploadtype") != "face" {
				t.Fatalf("upload=%s", req.URL)
			}
			reader, err := req.MultipartReader()
			if err != nil {
				t.Fatal(err)
			}
			part, err := reader.NextPart()
			if err != nil {
				t.Fatal(err)
			}
			if part.FormName() != "file" || !strings.HasSuffix(part.FileName(), ".jpg") || part.Header.Get("Content-Type") != "image/jpeg" {
				t.Fatalf("part=%v", part.Header)
			}
			img, err := jpeg.Decode(part)
			if err != nil || img.Bounds().Dx() != 8 {
				t.Fatalf("image=%v err=%v", img, err)
			}
			return responseWithBody(200, fmt.Sprintf(`{"result":true,"objectId":"uploaded-%d"}`, uploads)), nil
		case "/exam-ans/exam/phone/face-compare":
			if uploads != 2 || req.URL.Query().Get("currentFaceId") != "uploaded-1" || req.URL.Query().Get("relationid") != "paper" {
				t.Fatalf("compare=%s uploads=%d", req.URL, uploads)
			}
			return responseWithBody(200, `{"status":true,"data":{"facekey":"key","detail":{"collectObjectId":"collected","faceObjectId":"compared"},"origin":{"data":{"score":0.9,"hitStatus":1}}}}`), nil
		default:
			t.Fatalf("unexpected request=%s", req.URL)
			return nil, nil
		}
	})
	cache := &Session{}
	cache.SetCookies([]*http.Cookie{{Name: "UID", Value: "123456"}})
	result, err := cache.SubmitExamFaceContext(context.Background(), "paper", "course", "class", "cpi")
	if err != nil {
		t.Fatal(err)
	}
	var detection map[string]any
	if err = json.Unmarshal([]byte(result.DetectionResult), &detection); err != nil {
		t.Fatal(err)
	}
	extra := detection["extraData"].(map[string]any)
	if result.FaceKey != "key" || detection["collectedFaceId"] != "collected" || detection["currentFaceId"] != "compared" || detection["ignoreLiveDetectionStatus"] != float64(1) || extra["s_objectId"] != "uploaded-2" || len(detection) != 6 || len(extra) != 6 {
		t.Fatalf("result=%+v data=%v", result, detection)
	}
	eye, ok := extra["a_eye"].([]any)
	if !ok || len(eye) != 1 || (eye[0] != float64(-1) && eye[0] != float64(0)) {
		t.Fatalf("a_eye=%v", extra["a_eye"])
	}
	if score := extra["s_score"].(float64); score < .8 || score > .99 {
		t.Fatalf("score=%v", score)
	}
	if !reflect.DeepEqual(paths, []string{"/api/getUserFaceid", "/photo.jpg", "/api/token/uservalid", "/upload", "/upload", "/exam-ans/exam/phone/face-compare"}) {
		t.Fatalf("paths=%v", paths)
	}
}

func TestCxKittyWorkFetchIdentityAndSchoolPrefix(t *testing.T) {
	for _, school := range []string{"", "0", "school"} {
		t.Run(school, func(t *testing.T) {
			withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
				expected := "work"
				if school != "" && school != "0" {
					expected = school + "-work"
				}
				if req.URL.Path != "/android/mworkspecial" || req.URL.Query().Get("workid") != expected || req.URL.Query().Get("userid") != "123456" || req.Header.Get("User-Agent") != CxKittyUserAgent() {
					t.Fatalf("req=%s headers=%v", req.URL, req.Header)
				}
				return responseWithBody(200, "whole form"), nil
			})
			cache := &Session{}
			cache.SetCookies([]*http.Cookie{{Name: "UID", Value: "123456"}})
			if _, err := cache.WorkFetchQuestionContext(context.Background(), &WorkPoint{WorkID: "work", SchoolID: school, PUID: "ignored"}, 0, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCxKittyExamSignatureUsesFourBytePosSuffix(t *testing.T) {
	for _, qid := range []string{"11", ""} {
		signature := GetExamSignature("123456", qid, 123, 456)
		position := signature["pos"].(string)
		value := signature["value"].(string)
		if value != "(123|456)" || len(position) != len(value)*2+8 {
			t.Fatalf("signature=%v", signature)
		}
		if _, err := hex.DecodeString(position); err != nil {
			t.Fatal(err)
		}
		if len(signature["_edt"].(string)) != 16 {
			t.Fatalf("signature=%v", signature)
		}
	}
}
