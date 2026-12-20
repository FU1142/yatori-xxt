package api

import (
	"context"
	"errors"
	"fmt"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type WorkAnswer struct {
	CourseId, WordId, CurrentTime, CurrentCpi, CurrentUploadEnc, Cfid, Index        string
	AddTimes, LimitWorkSubmitTimes, MatchEnc, RandomOptions, QuestionDataType       string
	EncWork, TestUserRelationId, ClassId, Type, IsPhone, Imei, SubCount, RemainTime string
	TempSave, TimeOver, EncRemainTime, EncLastUpdateTime, Cpi, Enc, Source, Score   string
	UserId, Tid, EnterPageTime, AnsweredView, PaperGroupId, QuestionId              string
	ExamRelationId, AnswerId, RemainTimeParam                                       string
	QType                                                                           qcore.QType
	TypeName, QuestionTypeCode, QuestionTypeStr                                     string
	Question                                                                        qcore.Question
	Referer, WorkTimesEnc, SaveURL                                                  string
}

type WorkSubmitResponse struct {
	Body        string
	StatusCode  int
	ContentType string
	Location    string
}

func (cache *Session) doMobileHTMLGet(ctx context.Context, urlStr, referer string, retry int, lastErr error, trackRedirect bool) (string, string, error) {
	for {
		if retry < 0 {
			return "", "", lastErr
		}
		var finalURL string
		client := cache.requestClient()
		if trackRedirect {
			c := *client
			c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("太多重定向")
				}
				finalURL = req.URL.String()
				if len(via) > 0 {
					addCookies(req, via[0].Cookies())
				}
				return nil
			}
			client = &c
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
		if err != nil {
			return "", "", err
		}
		addHeaders(req, map[string]string{
			"User-Agent":                GetUA("mobile"),
			"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8",
			"Upgrade-Insecure-Requests": "1",
			"accept-language":           "zh_CN",
			"X-Requested-With":          "com.chaoxing.mobile",
			"Host":                      "mooc1-api.chaoxing.com",
			"Connection":                "keep-alive",
		})
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		addCookies(req, cache.cookies)
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return "", "", ctx.Err()
			}
			retry, lastErr = retry-1, err
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return "", "", err
		}
		if finalURL == "" && res.Request != nil && res.Request.URL != nil {
			finalURL = res.Request.URL.String()
		}
		return string(body), finalURL, nil
	}
}

func (cache *Session) FetchWorkListHTMLContext(ctx context.Context, courseId, classId, cpi string, retry int, lastErr error) (string, error) {
	body, _, err := cache.doMobileHTMLGet(ctx, "https://mooc1-api.chaoxing.com/work/task-list?courseId="+courseId+"&classId="+classId+"&cpi="+cpi, "", retry, lastErr, true)
	return body, err
}

func (cache *Session) FetchWorkEntryHTMLContext(ctx context.Context, taskrefId, msgId, courseId, userId, clazzId, enterType, encTask string, retry int, lastErr error) (string, string, error) {
	urlStr := "https://mooc1-api.chaoxing.com/android/mtaskmsgspecial?taskrefId=" + taskrefId + "&msgId=" + msgId + "&courseId=" + courseId + "&userId=" + userId + "&clazzId=" + clazzId + "&type=" + enterType + "&enc_task=" + encTask
	return cache.doMobileHTMLGet(ctx, urlStr, "", retry, lastErr, true)
}

func (cache *Session) FetchWorkPaperHTMLContext(ctx context.Context, courseId, classId, workId, source, msgId, cpi, workAnswerId, enc, keyboardDisplayRequiresUserAction, referer string, retry int, lastErr error) (string, error) {
	urlStr := "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doHomeWork?courseId=" + courseId + "&workId=" + workId + "&cpi=" + cpi + "&workAnswerId=" + workAnswerId + "&classId=" + classId + "&oldWorkId&mooc=1&msgId=" + msgId + "&source=" + source + "&checkIntegrity=true&enc=" + enc + "&keyboardDisplayRequiresUserAction=" + keyboardDisplayRequiresUserAction
	if referer == "" {
		referer = "https://mooc1-api.chaoxing.com/android/mtaskmsgspecial?" + url.Values{
			"taskrefId": {workId}, "msgId": {msgId}, "courseId": {courseId}, "classId": {classId}, "cpi": {cpi}, "source": {source},
		}.Encode()
	}
	body, _, err := cache.doMobileHTMLGet(ctx, urlStr, referer, retry, lastErr, false)
	return body, err
}

func (cache *Session) SaveWorkAnswerContext(ctx context.Context, question *WorkAnswer, tempSave bool) (WorkSubmitResponse, error) {
	if err := ctx.Err(); err != nil {
		return WorkSubmitResponse{}, err
	}
	if question == nil || question.CourseId == "" || question.ClassId == "" || question.WordId == "" || question.AnswerId == "" || question.QuestionId == "" || question.Index == "" || question.Enc == "" || question.EncWork == "" {
		return WorkSubmitResponse{}, errors.New("作业逐题写入缺少页面身份或凭证")
	}
	switch question.QuestionTypeCode {
	case "0", "1", "2", "3", "4", "6":
	default:
		return WorkSubmitResponse{}, errors.New("不支持的作业题型")
	}
	if len(question.Question.Answers) == 0 {
		return WorkSubmitResponse{}, errors.New("作业逐题答案为空")
	}
	endpoint := "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doNormalHomeWorkSubmit"
	query := url.Values{}
	if question.SaveURL != "" {
		parsed, err := url.Parse(question.SaveURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host != "mooc1-api.chaoxing.com" || parsed.Path != "/mooc-ans/work/phone/doNormalHomeWorkSubmit" {
			return WorkSubmitResponse{}, errors.New("作业页面 saveUrl 不是已验证的学习通手机端保存地址")
		}
		query = parsed.Query()
	}
	tempSaveStr := fmt.Sprintf("%v", tempSave)
	query.Set("tempSave", tempSaveStr)

	qid := question.QuestionId
	values := url.Values{
		"workExamUploadUrl":    {""},
		"workExamUploadCrcUrl": {""},
		"workRelationAnswerId": {question.AnswerId},
		"knowledgeid":          {"0"},
		"enc":                  {question.Enc},
		"source":               {question.Source},
		"encWork":              {question.EncWork},
		"workTimesEnc":         {question.WorkTimesEnc},
		"courseId":             {question.CourseId, question.CourseId},
		"workRelationId":       {question.WordId, question.WordId},
		"classId":              {question.ClassId, question.ClassId},
		"questionId":           {qid},
		"index":                {question.Index},
		"tempSave":             {tempSaveStr},
		"type" + qid:           {question.QuestionTypeCode},
		"score" + qid:          {question.Score},
	}
	switch question.QuestionTypeCode {
	case "0", "1":
		var answerStr string
		for _, a := range question.Question.Answers {
			code, ok := qcore.OptionKey(a, question.Question.Options)
			if !ok {
				return WorkSubmitResponse{}, fmt.Errorf("作业答案 %q 无法匹配页面选项", a)
			}
			answerStr += code
		}
		if question.QuestionTypeCode == "0" {
			values.Set("answer"+qid, answerStr)
		} else {
			values.Set("answers"+qid, qcore.SortMultipleChoiceAnswer(answerStr))
		}
	case "3":
		code, ok := qcore.OptionKey(question.Question.Answers[0], question.Question.Options)
		if !ok {
			return WorkSubmitResponse{}, errors.New("作业判断题答案无法匹配页面选项")
		}
		if code == "A" {
			values.Set("answer"+qid, "true")
		} else {
			values.Set("answer"+qid, "false")
		}
	case "2":
		var blankNum string
		for i, a := range question.Question.Answers {
			values.Set(fmt.Sprintf("answer%s%d", qid, i+1), a)
			blankNum += fmt.Sprintf("%d,", i+1)
		}
		values.Set("blankNum"+qid, blankNum)
	case "4", "6":
		values.Set("answer"+qid, question.Question.Answers[0])
	}
	if question.QuestionTypeCode == "0" || question.QuestionTypeCode == "1" || question.QuestionTypeCode == "3" {
		field := "answer" + qid
		if question.QuestionTypeCode == "1" {
			field = "answers" + qid
		}
		if values.Get(field) == "" {
			return WorkSubmitResponse{}, errors.New("作业答案无法匹配页面选项")
		}
	}

	client := *cache.requestClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"?"+query.Encode(), strings.NewReader(values.Encode()))
	if err != nil {
		return WorkSubmitResponse{}, fmt.Errorf("%w: 作业写请求未收到响应: %v", ErrRemoteWriteOutcomeUnknown, err)
	}
	addHeaders(req, map[string]string{
		"User-Agent":       GetUA("mobile"),
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"Origin":           "https://mooc1-api.chaoxing.com",
		"X-Requested-With": "XMLHttpRequest",
		"Accept-Language":  "zh-CN,en-US;q=0.9",
		"Content-Type":     "application/x-www-form-urlencoded; charset=UTF-8",
		"Host":             "mooc1-api.chaoxing.com",
		"Connection":       "keep-alive",
	})
	if question.Referer != "" {
		req.Header.Set("Referer", question.Referer)
	}
	addCookies(req, cache.cookies)
	res, err := client.Do(req)
	if err != nil {
		return WorkSubmitResponse{}, fmt.Errorf("%w: 作业写请求未收到响应: %v", ErrRemoteWriteOutcomeUnknown, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return WorkSubmitResponse{}, fmt.Errorf("%w: 读取作业写响应失败: %v", ErrRemoteWriteOutcomeUnknown, err)
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	response := WorkSubmitResponse{Body: string(body), StatusCode: res.StatusCode, ContentType: res.Header.Get("Content-Type"), Location: res.Header.Get("Location")}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if res.StatusCode == http.StatusFound {
			if target, parseErr := url.Parse(response.Location); parseErr == nil && target.Path == "/antispiderShowVerify.ac" {
				return response, fmt.Errorf("%w: location=%s", ErrImageCaptchaRequired, response.Location)
			}
		}
		return response, fmt.Errorf("%w: 作业写响应 HTTP %d location=%s body=%s", ErrRemoteWriteOutcomeUnknown, res.StatusCode, response.Location, response.Body)
	}
	if IsExplicitEncRejection(response.Body) {
		return response, fmt.Errorf("%w: %s", ErrEncRejected, response.Body)
	}
	return response, nil
}

func (cache *Session) FetchWorkQuestionHTMLContext(ctx context.Context, courseId, classId, workId, source, msgId, cpi, workAnswerId, enc, keyboardDisplayRequiresUserAction, referer string, index, retry int, lastErr error) (string, error) {
	urlStr := "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doHomeWork?courseId=" + courseId + "&workId=" + workId + "&cpi=" + cpi + "&workAnswerId=" + workAnswerId + "&classId=" + classId + "&mooc=1&source=" + source + "&enc=" + enc + "&keyboardDisplayRequiresUserAction=" + keyboardDisplayRequiresUserAction + "&index=" + fmt.Sprintf("%d", index)
	body, _, err := cache.doMobileHTMLGet(ctx, urlStr, referer, 0, nil, false)
	return body, err
}
