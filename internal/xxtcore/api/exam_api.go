package api

import (
	"context"
	cryptoRand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ExamAnswer struct {
	CourseId, TestPaperId, TestUserRelationId, ClassId, Type, IsPhone, Imei      string
	SubCount, RemainTime, TempSave, TimeOver, EncRemainTime, EncLastUpdateTime   string
	Cpi, Enc, Source, UserId, Tid, EnterPageTime, AnsweredView, ExitdTime, Score string
	PaperGroupId                                                                 string
	QuestionIndex                                                                int
	QuestionId, ExamRelationId, AnswerId, RemainTimeParam, SaveURL, Referer      string
	QType                                                                        qcore.QType
	TypeName, QuestionTypeCode, QuestionTypeStr                                  string
	Question                                                                     qcore.Question
}

type ExamStartResponse struct {
	StatusCode int
	Location   string
	Body       string
}

func (cache *Session) examEntryRequest(ctx context.Context, target string) (ExamStartResponse, error) {
	client := *cache.requestClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ExamStartResponse{}, err
	}
	setCxKittyHeaders(req)
	addCookies(req, cache.cookies)
	res, err := client.Do(req)
	if err != nil {
		return ExamStartResponse{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return ExamStartResponse{}, err
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	result := ExamStartResponse{StatusCode: res.StatusCode, Location: res.Header.Get("Location"), Body: string(body)}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusFound {
		return result, fmt.Errorf("考试入口 HTTP %d: %s", res.StatusCode, body)
	}
	return result, nil
}

func (cache *Session) SessionPUID() string {
	for _, c := range cache.cookies {
		if c.Name == "UID" {
			return c.Value
		}
	}
	return cache.UserID
}

func (cache *Session) FetchExamCoverHTMLContext(ctx context.Context, taskRefID, courseID, classID, userID, cpi, encTask string) (ExamStartResponse, error) {
	q := url.Values{
		"redo": {"1"}, "taskrefId": {taskRefID}, "courseId": {courseID}, "classId": {classID},
		"userId": {cache.SessionPUID()}, "role": {""}, "source": {"0"}, "enc_task": {encTask},
		"cpi": {cpi}, "vx": {"0"}, "examsignal": {"1"},
	}
	return cache.examEntryRequest(ctx, "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/task-exam?"+q.Encode())
}

func (cache *Session) StartExamContext(ctx context.Context, examID, courseID, classID, answerID, cpi, faceDetection, faceKey, faceResult, captchaValidate, code string) (ExamStartResponse, error) {
	q := url.Values{
		"courseId": {courseID}, "classId": {classID}, "examId": {examID}, "source": {"0"},
		"examAnswerId": {answerID}, "cpi": {cpi}, "keyboardDisplayRequiresUserAction": {"1"},
		"imei": {IMEI}, "faceDetection": {faceDetection}, "facekey": {faceKey},
		"faceDetectionResult": {faceResult}, "captchavalidate": {captchaValidate}, "jt": {"0"}, "code": {code},
	}
	return cache.examEntryRequest(ctx, "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/start?"+q.Encode())
}

func (cache *Session) FetchExamAnswerSheetContext(ctx context.Context, courseID, classID, examID, answerID, cpi, remain, lastUpdate, enc string) (string, error) {
	q := url.Values{
		"courseId": {courseID}, "classId": {classID}, "source": {"0"}, "start": {"0"}, "cpi": {cpi},
		"examRelationId": {examID}, "imei": {IMEI}, "examRelationAnswerId": {answerID},
		"remainTimeParam": {remain}, "relationAnswerLastUpdateTime": {lastUpdate}, "enc": {enc},
	}
	body, _, err := cache.FetchTaskPageHTMLContext(ctx, "exam", "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/loadAnswerStatic?"+q.Encode())
	return body, err
}

func (cache *Session) FetchExamListHTMLContext(ctx context.Context, courseId, classId, cpi string, retry int, lastErr error) (string, error) {
	cache.SetExamUserAgent(CxKittyUserAgent())
	body, _, err := cache.FetchTaskPageHTMLContext(ctx, "exam", "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/task-list?"+url.Values{"courseId": {courseId}, "classId": {classId}, "cpi": {cpi}}.Encode())
	return body, err
}

func (cache *Session) FetchExamQuestionHTMLContext(ctx context.Context, courseId, classId, tId, id, cpi, remainTimeParam, enc, relationAnswerLastUpdateTime string, index int) (string, error) {
	if courseId == "" || classId == "" || tId == "" || id == "" || cpi == "" {
		return "", errors.New("考试加载缺少课程、班级、试卷、答题记录或 cpi")
	}
	tag := "0"
	if remainTimeParam == "" || remainTimeParam == "0" {
		tag = "1"
	}
	q := url.Values{
		"keyboardDisplayRequiresUserAction": {"1"}, "source": {"0"}, "imei": {IMEI}, "p": {"1"},
		"start": {strconv.Itoa(index)}, "isphone": {"true"}, "monitorStatus": {"0"}, "monitorOp": {"-1"},
		"remainTimeParam": {remainTimeParam}, "relationAnswerLastUpdateTime": {relationAnswerLastUpdateTime},
		"enc": {enc}, "tag": {tag}, "courseId": {courseId}, "classId": {classId}, "tId": {tId}, "id": {id}, "cpi": {cpi},
	}
	body, _, err := cache.FetchTaskPageHTMLContext(ctx, "exam", "https://mooc1-api.chaoxing.com/exam-ans/exam/test/reVersionTestStartNew?"+q.Encode())
	return body, err
}

func (cache *Session) SaveExamAnswerDetailedContext(ctx context.Context, question *ExamAnswer, tempSave bool) (string, error) {
	if question == nil {
		return "", errors.New("考试提交缺少会话参数")
	}
	if question.CourseId == "" || question.ClassId == "" || question.TestPaperId == "" || question.TestUserRelationId == "" || question.UserId == "" || question.Enc == "" {
		return "", errors.New("考试提交缺少课程、班级、试卷、答题记录、用户或 enc")
	}
	if tempSave && question.QuestionId == "" {
		return "", errors.New("考试保存缺少题目")
	}
	sig := GetExamSignature(question.UserId, question.QuestionId, rand.Intn(901)+100, rand.Intn(901)+100)
	query := url.Values{
		"classId": {question.ClassId}, "courseId": {question.CourseId}, "cpi": {question.Cpi},
		"testPaperId": {question.TestPaperId}, "testUserRelationId": {question.TestUserRelationId},
		"tempSave": {strconv.FormatBool(tempSave)}, "pos": {sig["pos"].(string)}, "rd": {strconv.FormatFloat(sig["rd"].(float64), 'f', -1, 64)},
		"value": {sig["value"].(string)}, "_edt": {sig["_edt"].(string)}, "qid": {question.QuestionId}, "version": {"1"},
	}
	values := url.Values{
		"courseId": {question.CourseId}, "testPaperId": {question.TestPaperId}, "testUserRelationId": {question.TestUserRelationId},
		"classId": {question.ClassId}, "type": {"0"}, "isphone": {"true"}, "imei": {IMEI}, "subCount": {""},
		"remainTime": {question.RemainTime}, "tempSave": {strconv.FormatBool(tempSave)}, "timeOver": {"false"},
		"encRemainTime": {question.EncRemainTime}, "encLastUpdateTime": {question.EncLastUpdateTime}, "enc": {question.Enc},
		"userId": {question.UserId}, "source": {"0"}, "start": {strconv.Itoa(question.QuestionIndex)},
		"enterPageTime": {question.EncLastUpdateTime}, "monitorforcesubmit": {"0"}, "answeredView": {"0"}, "exitdtime": {"0"},
	}
	if question.QuestionId != "" {
		if err := constructExamQuestionForm(values, question); err != nil {
			return "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://mooc1.chaoxing.com/exam-ans/exam/test/reVersionSubmitTestNew?"+query.Encode(), strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	setCxKittyHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addCookies(req, cache.cookies)
	res, err := cache.requestClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: 考试写请求未收到响应: %v", ErrRemoteWriteOutcomeUnknown, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("%w: 读取考试写响应失败: %v", ErrRemoteWriteOutcomeUnknown, err)
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return string(body), fmt.Errorf("%w: 考试写响应 HTTP %d: %s", ErrRemoteWriteOutcomeUnknown, res.StatusCode, body)
	}
	if IsExplicitEncRejection(string(body)) {
		return string(body), fmt.Errorf("%w: %s", ErrEncRejected, body)
	}
	var result struct {
		Status string `json:"status"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Status == "" {
		return string(body), fmt.Errorf("%w: 考试写响应格式无效: %s", ErrRemoteWriteOutcomeUnknown, body)
	}
	if result.Status != "success" {
		return string(body), fmt.Errorf("考试提交失败: %s", result.Msg)
	}
	return string(body), nil
}

func (cache *Session) SaveExamAnswerContext(ctx context.Context, question *ExamAnswer) (string, error) {
	return cache.SaveExamAnswerDetailedContext(ctx, question, true)
}

func constructExamQuestionForm(values url.Values, question *ExamAnswer) error {
	id := question.QuestionId
	values.Set("type"+id, question.QuestionTypeCode)
	values.Set("questionId", id)
	values.Set("typeName"+id, map[string]string{"0": "单选题", "1": "多选题", "2": "填空题", "3": "判断题"}[question.QuestionTypeCode])
	values.Set("hidetext", "")
	if len(question.Question.Answers) == 0 {
		return errors.New("考试题目答案为空")
	}
	switch question.QuestionTypeCode {
	case "0", "1":
		var answer string
		for _, item := range question.Question.Answers {
			code, ok := qcore.OptionKey(item, question.Question.Options)
			if !ok {
				return fmt.Errorf("考试答案 %q 无法匹配页面选项", item)
			}
			answer += code
		}
		if question.QuestionTypeCode == "0" {
			values.Set("answer"+id, answer)
		} else {
			values.Set("answers"+id, qcore.SortMultipleChoiceAnswer(answer))
		}
	case "2":
		var blanks string
		for i, answer := range question.Question.Answers {
			values.Set("answer"+id+strconv.Itoa(i+1), answer)
			blanks += strconv.Itoa(i+1) + ","
		}
		values.Set("blankNum"+id, blanks)
	case "3":
		a := question.Question.Answers[0]
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "true", "正确", "对", "是", "√":
			values.Set("answer"+id, "true")
		case "false", "错误", "错", "否", "×":
			values.Set("answer"+id, "false")
		default:
			code, ok := qcore.OptionKey(a, question.Question.Options)
			if !ok {
				return fmt.Errorf("考试判断题答案 %q 无法匹配页面选项", a)
			}
			if code == "A" {
				values.Set("answer"+id, "true")
			} else {
				values.Set("answer"+id, "false")
			}
		}
	default:
		return fmt.Errorf("CxKitty 考试协议不支持题型 %s", question.QuestionTypeCode)
	}
	return nil
}

func tokenHex(n int) string {
	b := make([]byte, n)
	_, _ = cryptoRand.Read(b)
	return hex.EncodeToString(b)
}

func getTs() string { return strconv.FormatInt(time.Now().UnixNano()/1e6, 10) }

func GetExamSignature(uid, qid string, x, y int) map[string]interface{} {
	ts := getTs()
	r1, r2 := rand.Intn(9), rand.Intn(9)
	a := fmt.Sprintf("%s%s%d%d%s", tokenHex(16), ts[4:], r1, r2, qid)
	var temp int64
	for _, ch := range a {
		temp = (temp << 5) - temp + int64(ch)
	}
	salt := fmt.Sprintf("%d%d%d", r1, r2, (0x7fffffff&temp)%10)
	encVal := uid
	if qid != "" {
		encVal += "_" + qid
	}
	encVal += "|" + salt
	var sb strings.Builder
	for _, c := range encVal {
		sb.WriteString(strconv.Itoa(int(c)))
	}
	encVal2 := sb.String()
	b := len(encVal2) / 5
	c, _ := strconv.Atoi(string([]byte{encVal2[b], encVal2[2*b], encVal2[3*b], encVal2[4*b]}))
	d := len(encVal)/2 + 1
	first10, _ := strconv.Atoi(encVal2[:10])
	e := (int64(c)*int64(first10) + int64(d)) % 0x7FFFFFFF
	pos := fmt.Sprintf("(%d|%d)", x, y)
	var result strings.Builder
	for _, ch := range pos {
		key := int(math.Floor(float64(e) / float64(0x7FFFFFFF) * 0xFF))
		result.WriteString(fmt.Sprintf("%02x", int(ch)^key))
		e = (int64(c)*e + int64(d)) % 0x7FFFFFFF
	}
	return map[string]interface{}{
		"pos":   result.String() + tokenHex(4),
		"rd":    rand.Float64(),
		"value": pos,
		"_edt":  ts + salt,
	}
}
