package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

var (
	reWorkTotal     = regexp.MustCompile(`共包含\s*(\d+)\s*道题目`)
	reWorkRedoTotal = regexp.MustCompile(`共\s*(\d+)\s*题`)
	reWorkCpi       = regexp.MustCompile(`cpi=(\d+)`)
	reWorkAnswerID  = regexp.MustCompile(`workAnswerId=(\d+)`)
	reWorkEnc       = regexp.MustCompile(`enc=([a-fA-F0-9]+)`)
	reLeadNum       = regexp.MustCompile(`^\s*\d+\.\s*`)
	reMultiSpace    = regexp.MustCompile(`\s+`)
)

type Work struct {
	CanSubmit                                                             *bool  `json:"canSubmit,omitempty"`
	DeadlineFailed                                                        bool   `json:"-"`
	ID                                                                    string `json:"id"`
	Runnable                                                              bool   `json:"runnable"`
	CanRedo                                                               bool   `json:"canRedo,omitempty"`
	RemainingRedoTimes                                                    *int   `json:"remainingRedoTimes,omitempty"`
	Name                                                                  string `json:"name"`
	Status                                                                string `json:"status"`
	RemainTime                                                            string `json:"remain_time"`
	RawURL                                                                string `json:"raw_url"`
	Params                                                                map[string]string
	CourseId                                                              string `json:"course_id"`
	UserId                                                                string `json:"user_id"`
	ClazzId                                                               string `json:"clazz_id"`
	Type                                                                  string `json:"type"`
	EncTask                                                               string `json:"enc_task"`
	TaskRefId                                                             string `json:"taskrefId"`
	MsgId                                                                 string `json:"msgId"`
	CreatedAt                                                             int64  `json:"createdAt,omitempty"`
	OpenAt                                                                int64  `json:"openAt,omitempty"`
	EndAt                                                                 int64  `json:"endAt,omitempty"`
	FinishStandard                                                        string `json:"finishStandard,omitempty"`
	CaptchaCaptchaId, ValidatedCaptchaID, ExamRelationId                  string
	AnswerId                                                              string `json:"answerId"`
	Cpi, Validate                                                         string
	QuestionTotal                                                         int
	Enc, EncRemainTime, EncLastUpdateTime, Referer, SaveURL, WorkTimesEnc string
	UsePageAdapter                                                        bool
	QuestionURL                                                           string
	firstQuestion                                                         *WorkQuestion
}

type WorkQuestion struct {
	api.WorkAnswer
}

type parsedTaskListItem struct {
	Name, Status, RemainTime, RawURL string
	Params                           map[string]string
}

func parseTaskListHTML(html, kind string) ([]parsedTaskListItem, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("解析%s列表失败: %w", kind, err)
	}
	items := []parsedTaskListItem{}
	doc.Find("ul.nav li").Each(func(_ int, li *goquery.Selection) {
		rawURL, _ := li.Attr("data")
		parsed, _ := url.Parse(rawURL)
		params := map[string]string{}
		for k, v := range parsed.Query() {
			if len(v) > 0 {
				params[k] = v[0]
			}
		}
		div := li.Find("div")
		spans := div.Find("span")
		remain := ""
		if spans.Length() > 1 {
			remain = strings.TrimSpace(spans.Eq(1).Text())
		}
		mergeTaskScheduleParams(params, li, div)
		items = append(items, parsedTaskListItem{
			Name: strings.TrimSpace(div.Find("p").Text()), Status: strings.TrimSpace(spans.Eq(0).Text()),
			RemainTime: remain, RawURL: rawURL, Params: params,
		})
	})
	return items, nil
}

func ListWorksContext(ctx context.Context, cache *api.Session, course Course) ([]Work, error) {
	html, err := cache.FetchWorkListHTMLContext(ctx, course.CourseID, course.Key, strconv.Itoa(course.Cpi), 3, nil)
	if err != nil {
		return []Work{}, err
	}
	works, err := parseWorkListHTML(html)
	if err != nil {
		return nil, err
	}
	for i := range works {
		works[i].CourseId = FirstNonEmpty(works[i].CourseId, course.CourseID)
		works[i].ClazzId = FirstNonEmpty(works[i].ClazzId, course.Key)
		works[i].Cpi = FirstNonEmpty(works[i].Cpi, strconv.Itoa(course.Cpi))
	}
	return works, nil
}

func parseWorkListHTML(html string) ([]Work, error) {
	items, err := parseTaskListHTML(html, "作业")
	if err != nil {
		return []Work{}, err
	}
	works := make([]Work, 0, len(items))
	for _, it := range items {
		works = append(works, Work{
			Name: it.Name, Status: it.Status, RemainTime: it.RemainTime, RawURL: it.RawURL, Params: it.Params,
			TaskRefId: it.Params["taskrefId"], CourseId: it.Params["courseId"], UserId: it.Params["userId"],
			ClazzId: it.Params["clazzId"], Type: it.Params["type"], EncTask: it.Params["enc_task"], MsgId: it.Params["msgId"],
		})
	}
	return works, nil
}

func OpenWorkContext(ctx context.Context, cache *api.Session, exam *Work) error {
	if exam.UsePageAdapter {
		return enterWorkPageAdapterContext(ctx, cache, exam)
	}
	err := enterWorkMobileContext(ctx, cache, exam)
	if err == nil || errors.Is(err, ErrSliderCaptchaFailed) || !shouldTryWorkPageAdapter(err) || workPageTarget(exam) == "" {
		return err
	}
	if pageErr := enterWorkPageAdapterContext(ctx, cache, exam); pageErr != nil {
		return fmt.Errorf("手机端作业协议失败 (%v)，dotaskurl 页面适配失败: %w", err, pageErr)
	}
	return nil
}

func OpenWorkForSaveContext(ctx context.Context, cache *api.Session, exam *Work) error {
	return OpenWorkContext(ctx, cache, exam)
}

func enterWorkMobileContext(ctx context.Context, cache *api.Session, exam *Work) error {
	enterHtml, refererUrl, err := cache.FetchWorkEntryHTMLContext(ctx, exam.TaskRefId, exam.MsgId, exam.CourseId, exam.UserId, exam.ClazzId, exam.Type, exam.EncTask, 3, nil)
	if err != nil {
		return err
	}
	exam.Referer = refererUrl
	for _, blocked := range []string{"已过时效，不能操作", "作业已截止", "作业未开始", "尚未开始"} {
		if strings.Contains(enterHtml, blocked) {
			return fmt.Errorf("学习通限制: %s", blocked)
		}
	}
	if m := reWorkTotal.FindStringSubmatch(enterHtml); len(m) > 1 {
		exam.QuestionTotal, _ = strconv.Atoi(m[1])
	}
	if strings.Contains(enterHtml, "待重做") {
		if m := reWorkRedoTotal.FindStringSubmatch(enterHtml); len(m) > 1 {
			exam.QuestionTotal, _ = strconv.Atoi(m[1])
		}
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(enterHtml))
	if err != nil {
		return fmt.Errorf("解析作业入口失败: %w", err)
	}
	doc.Find("input[type='hidden']").Each(func(_ int, sel *goquery.Selection) {
		id, _ := sel.Attr("id")
		val, _ := sel.Attr("value")
		switch id {
		case "captchaCaptchaId":
			exam.CaptchaCaptchaId = val
		case "testPaperId":
			exam.ExamRelationId = val
		case "testUserRelationId":
			exam.AnswerId = val
		case "cpi":
			exam.Cpi = val
		}
	})
	if exam.CaptchaCaptchaId != "" {
		if exam.ValidatedCaptchaID != "" && exam.ValidatedCaptchaID != exam.CaptchaCaptchaId {
			exam.Validate, exam.ValidatedCaptchaID = "", ""
		}
		if exam.Validate == "" || exam.ValidatedCaptchaID != exam.CaptchaCaptchaId {
			slider := XueXiTSlider{CaptchaId: exam.CaptchaCaptchaId, Referer: refererUrl}
			validate, passErr := passSliderCaptcha(ctx, cache, &slider)
			if passErr != nil {
				return fmt.Errorf("作业%w: %w", ErrSliderCaptchaFailed, passErr)
			}
			exam.Validate, exam.ValidatedCaptchaID = validate, slider.CaptchaId
		}
	}
	cpi, answerId, enc := extractParams(enterHtml)
	exam.Cpi = FirstNonEmpty(cpi, exam.Cpi)
	exam.AnswerId = FirstNonEmpty(answerId, exam.AnswerId)
	exam.Enc = FirstNonEmpty(enc, exam.Enc)
	if exam.Cpi == "" || exam.Enc == "" {
		return errors.New("解析作业入口失败: 缺少 cpi 或 enc")
	}
	pullPaperHtml, err := cache.FetchWorkPaperHTMLContext(ctx, exam.CourseId, exam.ClazzId, exam.TaskRefId, "0", exam.MsgId, exam.Cpi, exam.AnswerId, exam.Enc, "1", exam.Referer, 3, nil)
	if err != nil {
		return err
	}
	if strings.Contains(pullPaperHtml, "已过时效，不能操作!") {
		return errors.New("已过时效，不能操作!")
	}
	qsEntity, err := HtmlWorkQuestionTurnEntity(pullPaperHtml)
	if err != nil {
		return err
	}
	if err := exam.applyQuestionContext(&qsEntity); err != nil {
		return err
	}
	exam.AnswerId, exam.Enc, exam.EncRemainTime, exam.EncLastUpdateTime = qsEntity.AnswerId, qsEntity.Enc, qsEntity.EncRemainTime, qsEntity.EncLastUpdateTime
	if exam.QuestionTotal <= 0 {
		return errors.New("解析作业入口失败: 缺少总题数")
	}
	if qsEntity.Index == "0" {
		exam.firstQuestion = &qsEntity
	}
	return nil
}

func firstSubmatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

func extractParams(js string) (string, string, string) {
	return firstSubmatch(reWorkCpi, js), firstSubmatch(reWorkAnswerID, js), firstSubmatch(reWorkEnc, js)
}

func (exam *Work) FetchWorkQuestionContext(ctx context.Context, cache *api.Session, index int) (WorkQuestion, error) {
	if index == 0 && exam.firstQuestion != nil {
		q := *exam.firstQuestion
		exam.firstQuestion = nil
		if q.Index != "0" {
			return WorkQuestion{}, errors.New("作业首题索引不匹配")
		}
		return q, nil
	}
	var pullQuestion string
	var err error
	if exam.UsePageAdapter {
		page, parseErr := url.Parse(exam.QuestionURL)
		if parseErr != nil {
			return WorkQuestion{}, parseErr
		}
		q := page.Query()
		q.Set("index", strconv.Itoa(index))
		page.RawQuery = q.Encode()
		pullQuestion, _, err = cache.FetchTaskPageHTMLContext(ctx, "work", page.String())
	} else {
		pullQuestion, err = cache.FetchWorkQuestionHTMLContext(ctx, exam.CourseId, exam.ClazzId, exam.TaskRefId, "0", exam.MsgId, exam.Cpi, exam.AnswerId, exam.Enc, "1", exam.Referer, index, 3, nil)
	}
	if err != nil {
		return WorkQuestion{}, err
	}
	qsEntity, err := HtmlWorkQuestionTurnEntity(pullQuestion)
	if err != nil {
		return WorkQuestion{}, err
	}
	if qsEntity.Index != strconv.Itoa(index) {
		return WorkQuestion{}, errors.New("作业题目索引与请求不一致")
	}
	if err := exam.applyQuestionContext(&qsEntity); err != nil {
		return WorkQuestion{}, err
	}
	return qsEntity, nil
}

func (exam *Work) applyQuestionContext(q *WorkQuestion) error {
	for _, f := range []struct{ name, page, expected string }{
		{"courseId", q.CourseId, exam.CourseId}, {"classId", q.ClassId, exam.ClazzId},
		{"workRelationId", q.WordId, exam.TaskRefId}, {"workRelationAnswerId", q.AnswerId, exam.AnswerId},
	} {
		if f.page != "" && f.expected != "" && f.page != f.expected {
			return fmt.Errorf("作业页面 %s=%s 与当前任务 %s 不一致", f.name, f.page, f.expected)
		}
	}
	q.CourseId = FirstNonEmpty(q.CourseId, exam.CourseId)
	q.ClassId = FirstNonEmpty(q.ClassId, exam.ClazzId)
	q.WordId = FirstNonEmpty(q.WordId, exam.TaskRefId)
	q.AnswerId = FirstNonEmpty(q.AnswerId, exam.AnswerId)
	if q.AnswerId == "" {
		return errors.New("作业页面缺少答题记录 workRelationAnswerId，已阻止保存")
	}
	q.ExamRelationId, q.RemainTimeParam, q.Tid, q.Referer = exam.ExamRelationId, exam.RemainTime, exam.TaskRefId, exam.Referer
	q.SaveURL = FirstNonEmpty(q.SaveURL, exam.SaveURL)
	q.WorkTimesEnc = FirstNonEmpty(q.WorkTimesEnc, exam.WorkTimesEnc)
	return nil
}

func (question *WorkQuestion) AnswerQuestionWithAI(cache *api.Session, classId, courseId, cpi string) error {
	aiAnswer, err := cache.AnswerWithAI(classId, courseId, cpi, qcore.BuildAiQuestionMessage(question.Question))
	if err != nil {
		return fmt.Errorf("学习通 AI 答题失败: %w", err)
	}
	answers, err := DecodeWorkAIAnswer(question.QType, aiAnswer)
	if err != nil {
		return fmt.Errorf("解析学习通 AI 回复失败: %w", err)
	}
	question.Question.Answers = answers
	return nil
}

func DecodeWorkAIAnswer(questionType qcore.QType, raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("AI 回复答案为空")
	}
	if questionType == qcore.ShortAnswer || questionType == qcore.TermExplanation || questionType == qcore.Essay {
		var answers []string
		if err := json.Unmarshal([]byte(trimmed), &answers); err == nil {
			if len(answers) != 1 || strings.TrimSpace(answers[0]) == "" {
				return nil, fmt.Errorf("AI 回复应包含一个非空答案，原始返回: %s", raw)
			}
			return []string{strings.TrimSpace(answers[0])}, nil
		}
		return []string{trimmed}, nil
	}
	var answers []string
	if err := json.Unmarshal([]byte(qcore.NormalizeJSONAnswerContent(trimmed)), &answers); err != nil {
		return nil, fmt.Errorf("AI 回复不是合法 JSON 数组，原始返回: %s: %w", raw, err)
	}
	if len(answers) == 0 {
		return nil, errors.New("AI 回复答案为空")
	}
	return answers, nil
}

func (question *WorkQuestion) SaveWorkAnswerContext(ctx context.Context, cache *api.Session, isSubmit bool) (api.WorkSubmitResponse, error) {
	return cache.SaveWorkAnswerContext(ctx, &question.WorkAnswer, !isSubmit)
}

var workTypeCodeMap = map[string]qcore.QType{
	"0": qcore.SingleChoice, "1": qcore.MultipleChoice, "2": qcore.FillInTheBlank,
	"3": qcore.TrueOrFalse, "4": qcore.ShortAnswer, "6": qcore.Essay,
}

func HtmlWorkQuestionTurnEntity(paperHtml string) (WorkQuestion, error) {
	paperDoc, err := goquery.NewDocumentFromReader(bytes.NewReader([]byte(paperHtml)))
	if err != nil {
		return WorkQuestion{}, fmt.Errorf("解析作业题目失败: %w", err)
	}
	questionId, _ := paperDoc.Find("#questionId").Attr("value")
	if strings.TrimSpace(questionId) == "" {
		return WorkQuestion{}, errors.New("解析作业题目失败: 缺少 questionId")
	}
	questionTypeCode, _ := paperDoc.Find(`input[name="type` + questionId + `"]`).Attr("value")
	questionTypeStr, _ := paperDoc.Find(`span.focusSpan`).Attr("aria-label")
	questionTypeStr = reLeadNum.ReplaceAllString(questionTypeStr, "")

	qt, ok := workTypeCodeMap[questionTypeCode]
	if !ok {
		return WorkQuestion{}, fmt.Errorf("解析作业题目失败: 不支持的题型 %s (%s)", questionTypeCode, questionTypeStr)
	}
	q := parseWorkQuestionDoc(paperDoc, qt)
	if q.QuestionId != questionId || strings.TrimSpace(q.Question.Content) == "" || paperDoc.Find("div.singleQuesId").Length() != 1 {
		return q, errors.New("解析作业题目失败: 题号、题干或逐题页面不匹配")
	}
	get := func(ids ...string) string {
		for _, id := range ids {
			if v, ok := paperDoc.Find("#" + id).Attr("value"); ok && v != "" {
				return v
			}
			if v, ok := paperDoc.Find(`input[name="` + id + `"]`).Attr("value"); ok && v != "" {
				return v
			}
		}
		return ""
	}
	q.CourseId, q.AnswerId = get("courseId"), get("workRelationAnswerId", "workAnswerId", "answerId")
	q.TestUserRelationId, q.ClassId, q.Type, q.IsPhone = get("testUserRelationId"), get("classId"), get("type"), get("isphone")
	q.Imei, q.SubCount, q.RemainTime, q.TempSave = get("imei"), get("subCount"), get("remainTime"), get("tempSave")
	q.TimeOver, q.EncRemainTime, q.EncLastUpdateTime = get("timeOver"), get("encRemainTime"), get("encLastUpdateTime")
	q.Cpi, q.Enc, q.Source, q.UserId = get("cpi"), get("enc"), get("source"), get("userId")
	q.Score, _ = paperDoc.Find(`input[name="score` + questionId + `"]`).Attr("value")
	q.EnterPageTime, q.AnsweredView, q.PaperGroupId = get("enterPageTime"), get("answeredView"), get("paperGroupId")
	q.WordId, q.CurrentTime, q.CurrentCpi = get("workRelationId", "workId"), get("currentTime"), get("currentCpi")
	q.CurrentUploadEnc, q.MatchEnc, q.Cfid = get("currentUploadEnc"), get("matchEnc"), get("cfid")
	q.AddTimes, q.LimitWorkSubmitTimes = get("addTimes"), get("limitWorkSubmitTimes")
	q.QuestionTypeCode, q.QuestionTypeStr = questionTypeCode, questionTypeStr
	q.EncWork, q.WorkTimesEnc, q.Index = get("encWork"), get("workTimesEnc"), get("index")
	return q, nil
}

func extractWorkTitle(sel *goquery.Selection) string {
	for _, s := range []string{`div.ans-cc.timuStyle.fontLabel.workWrap`, `div.ans-cc.workWrap`, `.workWrap`} {
		if t := sel.Find(s).First(); t.Length() > 0 {
			return extractQuestion(t)
		}
	}
	return ""
}

func parseWorkQuestionDoc(paperDoc *goquery.Document, qt qcore.QType) WorkQuestion {
	q := WorkQuestion{}
	q.QType, q.Question.Type = qt, qt.String()
	paperDoc.Find("div.singleQuesId").Each(func(_ int, sel *goquery.Selection) {
		if id, exists := sel.Attr("data"); exists {
			q.QuestionId = id
		}
		if qt == qcore.SingleChoice || qt == qcore.MultipleChoice {
			q.Question.Content = extractWorkTitle(sel)
			opts := map[string]string{}
			sel.Find(`div.centerSpan`).Each(func(_ int, s *goquery.Selection) {
				letter, _ := s.Attr("id")
				text := strings.TrimSpace(s.Text())
				if text == "" {
					text = strings.TrimSpace(s.Find("p").Text())
				}
				text = strings.TrimSpace(reMultiSpace.ReplaceAllString(text, " "))
				if letter != "" && text != "" {
					opts[letter] = text
				}
			})
			for ch := 'A'; ch <= 'N'; ch++ {
				if v := opts[string(ch)]; v != "" {
					q.Question.Options = append(q.Question.Options, v)
				} else {
					break
				}
			}
			return
		}
		if tn, exists := paperDoc.Find(`input[name="typeName` + q.QuestionId + `"]`).Attr("value"); exists {
			q.TypeName = tn
		}
		sel.Find(`.workWrap`).Each(func(_ int, s *goquery.Selection) { q.Question.Content = extractQuestion(s) })
		switch qt {
		case qcore.FillInTheBlank:
			sel.Find(`.blankItemName`).Each(func(_ int, s *goquery.Selection) {
				letter, _ := s.Attr(`aria-label`)
				q.Question.Options = append(q.Question.Options, letter)
			})
		case qcore.TrueOrFalse:
			sel.Find(`.Answer`).Each(func(_ int, s *goquery.Selection) {
				q.Question.Options = append(q.Question.Options, s.Find("span.check").Text()+s.Find("p.fl").Text())
			})
		}
	})
	return q
}
