package aggregation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

var (
	ErrExamCompleted = errors.New("考试已完成")
	reNeedCode       = regexp.MustCompile(`var *needcode *= *(\d+);`)
)

type Exam struct {
	DeadlineFailed                                          bool   `json:"-"`
	ID                                                      string `json:"id"`
	Runnable                                                bool   `json:"runnable"`
	CanRedo                                                 bool   `json:"canRedo,omitempty"`
	RemainingRedoTimes                                      *int   `json:"remainingRedoTimes,omitempty"`
	Name                                                    string `json:"name"`
	Status                                                  string `json:"status"`
	RemainTime                                              string `json:"remain_time"`
	RawURL                                                  string `json:"raw_url"`
	Params                                                  map[string]string
	CourseId                                                string `json:"course_id"`
	UserId                                                  string `json:"user_id"`
	ClazzId                                                 string `json:"clazz_id"`
	Type                                                    string `json:"type"`
	EncTask                                                 string `json:"enc_task"`
	TaskRefId                                               string `json:"taskrefId"`
	MsgId                                                   string `json:"msgId"`
	CreatedAt                                               int64  `json:"createdAt,omitempty"`
	OpenAt                                                  int64  `json:"openAt,omitempty"`
	EndAt                                                   int64  `json:"endAt,omitempty"`
	FinishStandard                                          string `json:"finishStandard,omitempty"`
	CaptchaCaptchaId, ValidatedCaptchaID, ExamRelationId    string
	AnswerId                                                string `json:"answerId"`
	Cpi, Validate                                           string
	QuestionTotal                                           int
	SaveURL, Referer, Enc, EncRemainTime, EncLastUpdateTime string
	MonitorEnc                                              string `json:"-"`
	NeedCode                                                bool   `json:"-"`
	NeedFace                                                bool   `json:"-"`
	NeedCaptcha                                             bool   `json:"-"`
	FaceKey                                                 string `json:"-"`
	FaceDetectionResult                                     string `json:"-"`
	RemainingSeconds                                        string `json:"-"`
	firstQuestion                                           *ExamQuestion
}

type ExamQuestion struct {
	api.ExamAnswer
}

func ListExamsContext(ctx context.Context, cache *api.Session, course Course) ([]Exam, error) {
	html, err := cache.FetchExamListHTMLContext(ctx, course.CourseID, course.Key, strconv.Itoa(course.Cpi), 3, nil)
	if err != nil {
		return []Exam{}, err
	}
	exams, err := parseExamListHTML(html)
	if err != nil {
		return nil, err
	}
	for i := range exams {
		exams[i].CourseId = FirstNonEmpty(exams[i].CourseId, course.CourseID)
		exams[i].ClazzId = FirstNonEmpty(exams[i].ClazzId, course.Key)
		exams[i].Cpi = FirstNonEmpty(exams[i].Cpi, strconv.Itoa(course.Cpi))
	}
	return exams, nil
}

func parseExamListHTML(html string) ([]Exam, error) {
	items, err := parseTaskListHTML(html, "考试")
	if err != nil {
		return []Exam{}, err
	}
	exams := make([]Exam, 0, len(items))
	for _, it := range items {
		exams = append(exams, Exam{
			Name: it.Name, Status: it.Status, RemainTime: it.RemainTime, RawURL: it.RawURL, Params: it.Params,
			TaskRefId: it.Params["taskrefId"], CourseId: it.Params["courseId"], UserId: it.Params["userId"],
			ClazzId: FirstNonEmpty(it.Params["clazzId"], it.Params["classId"]), Type: it.Params["type"],
			EncTask: it.Params["enc_task"], MsgId: it.Params["msgId"],
		})
	}
	return exams, nil
}

func OpenExamContext(ctx context.Context, cache *api.Session, exam *Exam) error {
	cache.SetExamUserAgent(api.CxKittyUserAgent())
	cover, err := cache.FetchExamCoverHTMLContext(ctx, exam.TaskRefId, exam.CourseId, exam.ClazzId, exam.UserId, exam.Cpi, exam.EncTask)
	if err != nil {
		return err
	}
	if cover.StatusCode == http.StatusFound {
		if redirect, parseErr := url.Parse(cover.Location); parseErr == nil && redirect.Path == "/exam-ans/exam/phone/look" {
			return ErrExamCompleted
		}
		return fmt.Errorf("考试封面返回非结果页重定向: %s", cover.Location)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(cover.Body))
	if err != nil {
		return fmt.Errorf("解析考试封面失败: %w", err)
	}
	if msg := firstExamRestrictionMessage(doc); msg != "" {
		return errors.New("学习通限制: " + msg)
	}
	hv := func(name string) string { return strings.TrimSpace(examPageValue(doc.Selection, name)) }
	exam.AnswerId = hv("testUserRelationId")
	exam.Cpi = FirstNonEmpty(hv("cpi"), exam.Cpi)
	exam.MonitorEnc = hv("monitorEnc")
	exam.CaptchaCaptchaId = hv("captchaCaptchaId")
	exam.NeedFace = hv("faceRecognitionCompare") != ""
	exam.NeedCaptcha = hv("captchaCheck") != ""
	if m := reNeedCode.FindStringSubmatch(cover.Body); len(m) == 2 {
		exam.NeedCode = m[1] != ""
	}
	if title := strings.TrimSpace(doc.Find("span.overHidden2").First().Text()); title != "" {
		exam.Name = title
	}
	if exam.AnswerId == "" {
		return errors.New("考试封面缺少 testUserRelationId")
	}
	exam.ExamRelationId, exam.UserId, exam.EncRemainTime, exam.EncLastUpdateTime = exam.TaskRefId, cache.SessionPUID(), "0", "0"
	if exam.NeedFace {
		face, faceErr := cache.SubmitExamFaceContext(ctx, exam.TaskRefId, exam.CourseId, exam.ClazzId, exam.Cpi)
		if faceErr != nil {
			return fmt.Errorf("考试人脸比对失败: %w", faceErr)
		}
		exam.FaceKey, exam.FaceDetectionResult = face.FaceKey, face.DetectionResult
	}
	if exam.NeedCaptcha {
		slider := XueXiTSlider{CaptchaId: exam.CaptchaCaptchaId, Referer: "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/task-exam"}
		validate, passErr := passSliderCaptcha(ctx, cache, &slider)
		if passErr != nil {
			return fmt.Errorf("考试%w: %w", ErrSliderCaptchaFailed, passErr)
		}
		exam.Validate, exam.ValidatedCaptchaID = validate, slider.CaptchaId
	}
	code := ""
	if exam.Params != nil {
		code = FirstNonEmpty(exam.Params["code"], exam.Params["examCode"])
	}
	faceFlag := "0"
	if exam.NeedFace {
		faceFlag = "1"
	}
	start, err := cache.StartExamContext(ctx, exam.TaskRefId, exam.CourseId, exam.ClazzId, exam.AnswerId, exam.Cpi, faceFlag, exam.FaceKey, exam.FaceDetectionResult, exam.Validate, code)
	if err != nil {
		return err
	}
	if start.StatusCode == http.StatusOK {
		return examStartError(start.Body)
	}
	if start.StatusCode != http.StatusFound {
		return fmt.Errorf("考试启动返回 HTTP %d", start.StatusCode)
	}
	redirect, err := url.Parse(start.Location)
	if err != nil {
		return fmt.Errorf("解析考试启动重定向失败: %w", err)
	}
	exam.Enc = redirect.Query().Get("enc")
	if exam.Enc == "" {
		return errors.New("考试启动重定向缺少 enc")
	}
	exam.Referer = redirect.String()
	first, err := exam.fetchQuestion(ctx, cache, 0)
	if err != nil {
		return err
	}
	exam.firstQuestion = &first
	return nil
}

func firstExamRestrictionMessage(doc *goquery.Document) string {
	for _, sel := range []string{"h2.color6.fs36.textCenter.marBom60.line64", "p.blankTips", "li.msg"} {
		if text := strings.TrimSpace(doc.Find(sel).First().Text()); text != "" {
			return text
		}
	}
	return ""
}

func examStartError(body string) error {
	if d, err := goquery.NewDocumentFromReader(strings.NewReader(body)); err == nil {
		if msg := firstExamRestrictionMessage(d); msg != "" {
			return errors.New("考试启动失败: " + msg)
		}
	}
	return errors.New("考试启动失败")
}

func (exam *Exam) updateDynamicState(enc, remainTime, lastUpdate string) {
	exam.Enc = FirstNonEmpty(strings.TrimSpace(enc), exam.Enc)
	exam.EncRemainTime = FirstNonEmpty(strings.TrimSpace(remainTime), exam.EncRemainTime)
	exam.EncLastUpdateTime = FirstNonEmpty(strings.TrimSpace(lastUpdate), exam.EncLastUpdateTime)
}

func (exam *Exam) FetchExamQuestionContext(ctx context.Context, cache *api.Session, index int) (ExamQuestion, error) {
	if index == 0 && exam.firstQuestion != nil {
		q := *exam.firstQuestion
		exam.firstQuestion = nil
		return q, nil
	}
	return exam.fetchQuestion(ctx, cache, index)
}

func (exam *Exam) fetchQuestion(ctx context.Context, cache *api.Session, index int) (ExamQuestion, error) {
	html, err := cache.FetchExamQuestionHTMLContext(ctx, exam.CourseId, exam.ClazzId, exam.ExamRelationId, exam.AnswerId, exam.Cpi, exam.EncRemainTime, exam.Enc, exam.EncLastUpdateTime, index)
	if err != nil {
		return ExamQuestion{}, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return ExamQuestion{}, err
	}
	if msg := strings.TrimSpace(doc.Find("p.blankTips").First().Text()); msg != "" {
		return ExamQuestion{}, fmt.Errorf("拉取考试题目失败: %s", msg)
	}
	question, err := HtmlQuestionTurnEntity(html)
	if err != nil {
		return ExamQuestion{}, err
	}
	if question.Enc == "" || question.EncRemainTime == "" || question.EncLastUpdateTime == "" || question.RemainTime == "" {
		return ExamQuestion{}, errors.New("考试题目缺少动态计时参数")
	}
	if err = exam.applyQuestionContext(&question); err != nil {
		return ExamQuestion{}, err
	}
	question.QuestionIndex = index
	exam.updateDynamicState(question.Enc, question.EncRemainTime, question.EncLastUpdateTime)
	exam.RemainingSeconds = question.RemainTime
	sheet, err := cache.FetchExamAnswerSheetContext(ctx, exam.CourseId, exam.ClazzId, exam.ExamRelationId, exam.AnswerId, exam.Cpi, exam.EncRemainTime, exam.EncLastUpdateTime, exam.Enc)
	if err != nil {
		return ExamQuestion{}, err
	}
	total, err := parseExamAnswerSheetTotal(sheet)
	if err != nil {
		return ExamQuestion{}, err
	}
	if exam.QuestionTotal != 0 && exam.QuestionTotal != total {
		return ExamQuestion{}, errors.New("考试答题卡题数发生变化")
	}
	exam.QuestionTotal = total
	return question, nil
}

func parseExamAnswerSheetTotal(html string) (int, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return 0, err
	}
	indices := map[int]bool{}
	var parseErr error
	doc.Find("ul li[data]").Each(func(_ int, sel *goquery.Selection) {
		val, _ := sel.Attr("data")
		idx, err := strconv.Atoi(val)
		if err != nil || idx < 0 || indices[idx] {
			parseErr = errors.New("考试答题卡题号无效或重复")
			return
		}
		indices[idx] = true
	})
	if parseErr != nil {
		return 0, parseErr
	}
	if len(indices) == 0 {
		return 0, errors.New("考试答题卡无题目")
	}
	for i := 0; i < len(indices); i++ {
		if !indices[i] {
			return 0, errors.New("考试答题卡题号不连续")
		}
	}
	return len(indices), nil
}

func (exam *Exam) ApplySubmitResponse(body string) error {
	var resp struct {
		Status string `json:"status"`
		Data   string `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		return fmt.Errorf("解析考试提交动态参数失败: %w", err)
	}
	if resp.Status != "success" {
		return errors.New("考试保存未返回 success 状态")
	}
	parts := strings.Split(resp.Data, "|")
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return errors.New("考试提交响应缺少 data 动态参数")
	}
	if _, err := strconv.ParseInt(parts[0], 10, 64); err != nil {
		return fmt.Errorf("考试保存时间参数无效: %w", err)
	}
	if _, err := strconv.ParseInt(parts[1], 10, 64); err != nil {
		return fmt.Errorf("考试保存剩余时间无效: %w", err)
	}
	exam.EncLastUpdateTime, exam.EncRemainTime, exam.Enc = parts[0], parts[1], parts[2]
	return nil
}

func (exam *Exam) applyQuestionContext(q *ExamQuestion) error {
	for _, f := range []struct{ name, page, expected string }{
		{"courseId", q.CourseId, exam.CourseId}, {"classId", q.ClassId, exam.ClazzId},
		{"testPaperId", q.TestPaperId, exam.ExamRelationId}, {"testUserRelationId", q.TestUserRelationId, exam.AnswerId},
	} {
		if f.page != "" && f.expected != "" && f.page != f.expected {
			return fmt.Errorf("考试页面 %s=%s 与当前任务 %s 不一致", f.name, f.page, f.expected)
		}
	}
	q.CourseId, q.ClassId = FirstNonEmpty(q.CourseId, exam.CourseId), FirstNonEmpty(q.ClassId, exam.ClazzId)
	q.Cpi, q.UserId, q.Type = FirstNonEmpty(q.Cpi, exam.Cpi), exam.UserId, FirstNonEmpty(q.Type, exam.Type)
	q.TestPaperId = FirstNonEmpty(q.TestPaperId, exam.ExamRelationId)
	q.TestUserRelationId = FirstNonEmpty(q.TestUserRelationId, exam.AnswerId)
	q.ExamRelationId, q.AnswerId, q.Tid = q.TestPaperId, q.TestUserRelationId, q.TestPaperId
	q.RemainTimeParam, q.SaveURL, q.Referer = q.EncRemainTime, FirstNonEmpty(q.SaveURL, exam.SaveURL), exam.Referer
	return nil
}

func (question *ExamQuestion) AnswerQuestionWithAI(cache *api.Session, classId, courseId, cpi string) error {
	aiAnswer, err := cache.AnswerWithAI(classId, courseId, cpi, qcore.BuildAiQuestionMessage(question.Question))
	if err != nil {
		return fmt.Errorf("学习通 AI 答题失败: %w", err)
	}
	var answers []string
	if err := json.Unmarshal([]byte(aiAnswer), &answers); err != nil {
		return fmt.Errorf("解析 AI 回复失败: %w", err)
	}
	if len(answers) == 0 {
		return errors.New("AI 回复答案为空")
	}
	question.Question.Answers = answers
	return nil
}

func (exam *Exam) FinalSubmitContext(ctx context.Context, cache *api.Session) (string, error) {
	return cache.SaveExamAnswerDetailedContext(ctx, &api.ExamAnswer{
		CourseId: exam.CourseId, ClassId: exam.ClazzId, TestPaperId: exam.ExamRelationId, TestUserRelationId: exam.AnswerId, Cpi: exam.Cpi,
		UserId: exam.UserId, Enc: exam.Enc, EncRemainTime: exam.EncRemainTime, EncLastUpdateTime: exam.EncLastUpdateTime, RemainTime: exam.RemainingSeconds,
	}, false)
}

func HtmlQuestionTurnEntity(paperHtml string) (ExamQuestion, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(paperHtml))
	if err != nil {
		return ExamQuestion{}, fmt.Errorf("解析考试题目失败: %w; 响应: %s", err, paperHtml)
	}
	get := func(name string) string { return examPageValue(doc.Selection, name) }
	questionId := get("questionId")
	blocks := doc.Find("div.questionWrap")
	if questionId == "" && blocks.Length() == 1 {
		questionId, _ = blocks.First().Attr("data")
	}
	block := blocks.FilterFunction(func(_ int, sel *goquery.Selection) bool { id, _ := sel.Attr("data"); return id == questionId })
	if questionId == "" || block.Length() != 1 {
		return ExamQuestion{}, fmt.Errorf("解析考试题目失败: 缺少唯一题目 ID 或题目容器; 响应: %s", paperHtml)
	}
	q := ExamQuestion{}
	q.QuestionId = questionId
	q.QuestionTypeCode = FirstNonEmpty(examPageValue(block, "type"+questionId), get("type"+questionId))
	q.QuestionTypeStr = FirstNonEmpty(examPageValue(block, "typeName"+questionId), get("typeName"+questionId))
	q.TypeName = q.QuestionTypeStr
	qt, ok := map[string]qcore.QType{"0": qcore.SingleChoice, "1": qcore.MultipleChoice, "2": qcore.FillInTheBlank, "3": qcore.TrueOrFalse}[q.QuestionTypeCode]
	if !ok {
		return ExamQuestion{}, fmt.Errorf("解析考试题目失败: 不支持的题型 %q; 响应: %s", q.QuestionTypeCode, paperHtml)
	}
	q.QType, q.Question.Type = qt, qt.String()
	q.Question.Content = extractQuestion(block.Find(".tit").First())
	if strings.TrimSpace(q.Question.Content) == "" {
		return ExamQuestion{}, fmt.Errorf("解析考试题目失败: 考试题目缺少题干; 响应: %s", paperHtml)
	}
	switch q.QuestionTypeCode {
	case "0", "1":
		opts := map[string]string{}
		block.Find("div.answerList.radioList").Each(func(_ int, sel *goquery.Selection) {
			letter, _ := sel.Attr("name")
			if text := strings.TrimSpace(sel.Find("cc").Text()); letter != "" && text != "" {
				opts[letter] = letter + text
			}
		})
		for ch := 'A'; ch <= 'N'; ch++ {
			if opt := opts[string(ch)]; opt != "" {
				q.Question.Options = append(q.Question.Options, opt)
			}
		}
		if len(q.Question.Options) < 2 {
			return ExamQuestion{}, fmt.Errorf("解析考试题目失败: 选择题缺少选项; 响应: %s", paperHtml)
		}
	case "3":
		block.Find(".answerList").Each(func(_ int, sel *goquery.Selection) {
			q.Question.Options = append(q.Question.Options, strings.TrimSpace(sel.Find(".No").Text())+extractQuestion(sel.Find(".answerInfo").First()))
		})
	default:
		block.Find(".completionList").Each(func(_ int, sel *goquery.Selection) {
			q.Question.Options = append(q.Question.Options, strings.TrimSpace(sel.Find(".grayTit").Text()))
		})
	}
	q.CourseId, q.TestPaperId, q.TestUserRelationId = get("courseId"), get("testPaperId"), get("testUserRelationId")
	q.ClassId, q.Type, q.IsPhone, q.Imei = get("classId"), get("type"), get("isphone"), get("imei")
	q.SubCount, q.RemainTime, q.TempSave, q.TimeOver = get("subCount"), get("remainTime"), get("tempSave"), get("timeOver")
	q.EncRemainTime, q.EncLastUpdateTime, q.Cpi, q.Enc = get("encRemainTime"), get("encLastUpdateTime"), get("cpi"), get("enc")
	q.SaveURL, q.Source, q.UserId, q.EnterPageTime = get("saveUrl"), get("source"), get("userId"), get("enterPageTime")
	q.AnsweredView, q.ExitdTime, q.PaperGroupId, q.Score = get("answeredView"), get("exitdtime"), get("paperGroupId"), get("score"+questionId)
	if q.SaveURL == "" {
		q.SaveURL, _ = doc.Find("form#submitTest").Attr("action")
	}
	return q, nil
}

func examPageValue(root *goquery.Selection, name string) string {
	val, _ := root.Find("input").FilterFunction(func(_ int, sel *goquery.Selection) bool {
		id, _ := sel.Attr("id")
		fn, _ := sel.Attr("name")
		return id == name || fn == name
	}).First().Attr("value")
	return val
}

func extractQuestion(root *goquery.Selection) string {
	var text strings.Builder
	root.Contents().Each(func(_ int, sel *goquery.Selection) {
		label, _ := sel.Attr("aria-label")
		switch goquery.NodeName(sel) {
		case "h3", "script", "style":
		case "img":
			h, _ := goquery.OuterHtml(sel)
			text.WriteString(h)
		case "#text":
			text.WriteString(sel.Text())
		case "br":
			text.WriteString(" ")
		default:
			if label != "题干" {
				text.WriteString(extractQuestion(sel))
			}
		}
	})
	return strings.Join(strings.Fields(text.String()), " ")
}
