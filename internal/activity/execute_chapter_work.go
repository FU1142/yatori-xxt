package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"sort"
	"strconv"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

var errIncompleteChapterWorkAnswer = errors.New("章节测试答案不完整")

func (activity *XXTActivity) runChapterWorkTask(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, workPoint xuexitongApi.WorkPoint, prefetch taskPrefetch) error {
	release, err := activity.acquireWorkExamSlot(ctx)
	if err != nil {
		return err
	}
	slotHeld := true
	defer func() {
		if slotHeld {
			release()
		}
	}()
	mobileCard := prefetch.Card
	if mobileCard == nil {
		var err error
		mobileCard, _, err = pageMobileChapterCardAction(ctx, session.remoteSession, coursepkg.AtoiOrZero(workPoint.ClassID), coursepkg.AtoiOrZero(workPoint.CourseID), workPoint.KnowledgeID, workPoint.CardIndex, course.Cpi)
		if err != nil {
			activity.log(activity.taskPrefix(meta) + " 章节测试任务点预检失败: " + err.Error())
			return err
		}
	}

	questionSet, skip, err := activity.loadChapterWorkQuestion(ctx, session.remoteSession, meta, course, workPoint, mobileCard)
	if err != nil || skip {
		return err
	}

	answerErr := answerChapterWorkFn(withChapterTestAnswerDelay(ctx), activity, session.remoteSession, &questionSet)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if answerErr != nil {
		activity.log(activity.taskPrefix(meta) + " 章节测试自动答题未完成: " + answerErr.Error())
	}

	submit := answerErr == nil && !hasUnansweredChapterQuestion(&questionSet)
	actionName := submitActionName("章节测试", submit)
	activity.log(fmt.Sprintf("%s 章节测试提交决策: action=%s answered=%t", activity.taskPrefix(meta), actionName, answerErr == nil))
	submissionResponse, submitErr := saveChapterWorkAnswerFn(ctx, session.remoteSession, questionSet, submit)
	if submitErr != nil {
		activity.log(activity.taskPrefix(meta) + " " + actionName + "失败: " + submitErr.Error() + "；" + submissionResponseBody(submissionResponse))
		if isTerminalChapterWorkSubmitError(submitErr) {
			return terminalTaskError(submitErr)
		}
		return submitErr
	}
	reportErr := requireSuccessfulSubmitReport(submissionResponse, actionName, !submit)
	if success, decodeErr := decodeSubmitSuccess(submissionResponse, !submit); decodeErr == nil && !success {
		activity.log(activity.taskPrefix(meta) + " " + actionName + "异常: " + reportErr.Error() + "；" + submissionResponseBody(submissionResponse))
		return terminalTaskError(reportErr)
	}
	if answerErr != nil {
		if reportErr != nil {
			activity.log(activity.taskPrefix(meta) + " " + actionName + "异常: " + reportErr.Error() + "；" + submissionResponseBody(submissionResponse))
			return terminalTaskError(reportErr)
		}
		activity.log(activity.taskPrefix(meta) + " " + actionName + "结果: " + summarizeRemoteResponse(submissionResponse, nil))
		return unfinishedTaskError(answerErr)
	}
	if reportErr == nil {
		activity.log(activity.taskPrefix(meta) + " " + actionName + "结果: " + summarizeRemoteResponse(submissionResponse, nil))
		release()
		slotHeld = false
		sleepContextForChapterTest(ctx, randomDelay(10, 30))
		return nil
	}
	activity.log(activity.taskPrefix(meta) + " " + actionName + "异常: " + reportErr.Error() + "；" + submissionResponseBody(submissionResponse))
	return unfinishedTaskError(reportErr)
}

func defaultAnswerChapterWork(ctx context.Context, activity *XXTActivity, remoteSession *xuexitongApi.Session, question *xuexitongApi.Question) error {
	return activity.answerChapterWork(ctx, remoteSession, question)
}

func (activity *XXTActivity) loadChapterWorkQuestion(ctx context.Context, remoteSession *xuexitongApi.Session, meta taskMeta, course aggregation.Course, workPoint xuexitongApi.WorkPoint, mobileCard any) (xuexitongApi.Question, bool, error) {
	refreshedPoint := workPoint
	flag, detectErr := refreshedPoint.AttachmentsDetection(mobileCard)
	if detectErr != nil {
		activity.log(activity.taskPrefix(meta) + " 章节测试任务点预检失败: " + detectErr.Error())
		return xuexitongApi.Question{}, false, detectErr
	}
	if !flag {
		activity.log(activity.taskPrefix(meta) + " 该章节测试非任务点或已完成，已自动跳过")
		return xuexitongApi.Question{}, true, nil
	}

	questionSet, err := fetchChapterWorkQuestionFn(ctx, remoteSession, &refreshedPoint)
	if err != nil {
		activity.saveChapterQuestionDiagnostic(meta, refreshedPoint, err)
		if strings.Contains(err.Error(), "已截止，不能作答") {
			activity.log(activity.taskPrefix(meta) + " 章节测试已截止，已自动跳过")
			return xuexitongApi.Question{}, true, nil
		}
		var chapterNotOpened aggregation.ChapterNotOpened
		if errors.As(err, &chapterNotOpened) {
			activity.log(activity.taskPrefix(meta) + " 章节测试被前置任务阻塞: " + err.Error())
			return xuexitongApi.Question{}, false, unfinishedTaskError(err)
		}
		activity.log(activity.taskPrefix(meta) + " 拉取章节测试题目失败: " + err.Error())
		return xuexitongApi.Question{}, false, err
	}
	fillChapterWorkQuestionContext(&questionSet, workPoint, course)
	if !hasAnswerableChapterQuestion(&questionSet) {
		activity.log(activity.taskPrefix(meta) + " 章节测试任务点题目为空，记为未完成")
		return xuexitongApi.Question{}, false, unfinishedTaskError(errors.New("学习通仍有未完成任务点"))
	}
	activity.log(fmt.Sprintf("%s 章节测试题目解析: total=%d choice=%d judge=%d fill=%d short=%d term=%d essay=%d matching=%d other=%d",
		activity.taskPrefix(meta),
		len(questionSet.Choice)+len(questionSet.Judge)+len(questionSet.Fill)+len(questionSet.Short)+len(questionSet.TermExplanation)+len(questionSet.Essay)+len(questionSet.Matching)+len(questionSet.Other),
		len(questionSet.Choice), len(questionSet.Judge), len(questionSet.Fill), len(questionSet.Short),
		len(questionSet.TermExplanation), len(questionSet.Essay), len(questionSet.Matching), len(questionSet.Other)))
	return questionSet, false, nil
}

func fillChapterWorkQuestionContext(question *xuexitongApi.Question, workPoint xuexitongApi.WorkPoint, course aggregation.Course) {
	if question.CourseId == "" {
		question.CourseId = workPoint.CourseID
	}
	if question.ClassId == "" {
		question.ClassId = workPoint.ClassID
	}
	if question.Cpi == "" {
		question.Cpi = workPoint.Cpi
		if question.Cpi == "" {
			question.Cpi = strconv.Itoa(course.Cpi)
		}
	}
	if question.Knowledgeid == "" && workPoint.KnowledgeID != 0 {
		question.Knowledgeid = strconv.Itoa(workPoint.KnowledgeID)
	}
	if question.WorkId == "" {
		question.WorkId = workPoint.WorkID
	}
	if question.OldWorkId == "" {
		question.OldWorkId = workPoint.WorkID
	}
	if question.JobId == "" {
		question.JobId = workPoint.JobID
	}
}

type chapterTestAnswerDelayKey struct{}

func withChapterTestAnswerDelay(ctx context.Context) context.Context {
	return context.WithValue(ctx, chapterTestAnswerDelayKey{}, true)
}

func (activity *XXTActivity) answerChapterWork(ctx context.Context, remoteSession *xuexitongApi.Session, question *xuexitongApi.Question) (err error) {
	ensureQuestionAnswerMaps(question)
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("学习通内置 AI 答题异常: %v", r)
		}
	}()
	var answerErrors []error
	chapterTestDelay := ctx.Value(chapterTestAnswerDelayKey{}) == true
	questionStarted := false
	answerResult := func(ctx context.Context, c *xuexitongApi.Session, q *xuexitongApi.Question, m qcore.AIChatMessages) (xuexitongApi.XXTAIAnswerResult, error) {
		return getXXTAIAnswerResultAction(ctx, c, q.ClassId, q.CourseId, q.Cpi, m)
	}
	answer := func(qid, questionType, text string, options any, setter xuexitongApi.AnswerSetter, message qcore.AIChatMessages) {
		if err := ctx.Err(); err != nil {
			answerErrors = append(answerErrors, err)
			return
		}
		if chapterTestDelay && questionStarted && !sleepContextForChapterTest(ctx, randomDelay(3, 10)) {
			answerErrors = append(answerErrors, ctx.Err())
			return
		}
		questionStarted = true
		activity.log(fmt.Sprintf("章节测试题目: qid=%s type=%s 题干=%s 选项=%v", qid, questionType, text, options))
		if strings.TrimSpace(text) == "" {
			activity.log(fmt.Sprintf("章节测试题干解析为空: qid=%s type=%s，无法可靠答题，已跳过 AI 请求", qid, questionType))
			answerErrors = append(answerErrors, fmt.Errorf("题目 %s: 题目内容为空，跳过 AI 请求", qid))
			return
		}
		if answers, ok := activity.lookupQuestionBank(ctx, chapterBankQuestion(text, qcore.Index(questionType), setter), "qid="+qid); ok {
			if normalized, err := normalizeChapterAnswer(setter, answers); err == nil {
				setter.SetAnswers(normalized)
				return
			} else {
				activity.log("题库章节答案校验失败，回退 AI: " + err.Error())
			}
		}
		if ctx.Err() != nil {
			answerErrors = append(answerErrors, ctx.Err())
			return
		}
		if providers := activity.externalAIProviders(); len(providers) > 0 {
			var externalAnswers []string
			_, externalErr := qcore.ChatWithResponsesPoolObserved(ctx, providers, message, func(raw string) error {
				var parsed []string
				if err := json.Unmarshal([]byte(qcore.NormalizeJSONAnswerContent(raw)), &parsed); err != nil {
					return fmt.Errorf("外部 AI 回复不是 JSON 字符串数组: %w", err)
				}
				var err error
				externalAnswers, err = normalizeChapterAnswer(setter, parsed)
				return err
			}, func(attempt qcore.ResponsesAttempt) {
				activity.logDiagnostic(fmt.Sprintf("章节测试外部 AI 尝试: qid=%s provider=%s protocol=%s endpoint=%s attempt=%d http=%d parse_limit_exceeded=%t body=%s error=%s", qid, attempt.Provider, attempt.Protocol, attempt.Endpoint, attempt.Number, attempt.StatusCode, attempt.ParseLimitExceeded, attempt.ResponseBody, attempt.Error), attempt.Error)
			})
			if externalErr == nil {
				setter.SetAnswers(externalAnswers)
				return
			}
			activity.log(fmt.Sprintf("章节测试外部 AI 全部失败: qid=%s reason=%s", qid, externalErr))
			if ctx.Err() != nil {
				answerErrors = append(answerErrors, ctx.Err())
				return
			}
		}
		for attempt := 0; attempt < 2; attempt++ {
			requestBody, _ := json.Marshal(message)
			activity.log(fmt.Sprintf("章节测试 AI 请求: qid=%s attempt=%d body=%s", qid, attempt+1, requestBody))
			result, answerErr := answerResult(ctx, remoteSession, question, message)
			activity.log(fmt.Sprintf("章节测试 AI 返回: qid=%s raw=%s parsed=%v", qid, result.Raw, result.Answers))
			if answerErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					answerErrors = append(answerErrors, ctxErr)
					return
				}
				activity.log(fmt.Sprintf("章节测试单题请求失败: qid=%s attempt=%d reason=%s", qid, attempt+1, answerErr))
				if attempt == 1 {
					answerErrors = append(answerErrors, fmt.Errorf("题目 %s: %w", qid, answerErr))
					return
				}
				message.Messages = append(append([]qcore.Message(nil), message.Messages...), qcore.Message{Role: "assistant", Content: result.Raw}, qcore.Message{Role: "user", Content: "上次回复无法解析：" + answerErr.Error() + "。请仅重新回答当前题，返回 JSON 字符串数组，选择题填写选项原文，不能输出对象或解释。"})
				continue
			}
			answers, validationErr := normalizeChapterAnswer(setter, result.Answers)
			if validationErr == nil {
				setter.SetAnswers(answers)
				return
			}
			activity.log(fmt.Sprintf("章节测试单题答案校验失败: qid=%s reason=%s", qid, validationErr))
			if attempt == 1 {
				answerErrors = append(answerErrors, fmt.Errorf("题目 %s: %w", qid, validationErr))
				return
			}
			message.Messages = append(append([]qcore.Message(nil), message.Messages...), qcore.Message{Role: "assistant", Content: result.Raw}, qcore.Message{Role: "user", Content: "上次答案未通过校验：" + validationErr.Error() + "。请仅重新回答当前题，返回 JSON 字符串数组，选择题填写选项原文，不能猜测不存在的选项。"})
		}
	}
	for i := range question.Choice {
		message := aggregation.AIProblemMessage(question.Title, question.Choice[i].Type.String(), xuexitongApi.ExamTurn{
			XueXChoiceQue: question.Choice[i],
		})
		answer(question.Choice[i].Qid, question.Choice[i].Type.String(), question.Choice[i].Text, question.Choice[i].Options, &question.Choice[i], message)
	}
	for i := range question.Judge {
		message := aggregation.AIProblemMessage(question.Title, question.Judge[i].Type.String(), xuexitongApi.ExamTurn{
			XueXJudgeQue: question.Judge[i],
		})
		answer(question.Judge[i].Qid, question.Judge[i].Type.String(), question.Judge[i].Text, question.Judge[i].Options, &question.Judge[i], message)
	}
	for i := range question.Fill {
		message := aggregation.AIProblemMessage(question.Title, question.Fill[i].Type.String(), xuexitongApi.ExamTurn{
			XueXFillQue: question.Fill[i],
		})
		answer(question.Fill[i].Qid, question.Fill[i].Type.String(), question.Fill[i].Text, nil, &question.Fill[i], message)
	}
	for i := range question.Short {
		message := aggregation.AIProblemMessage(question.Title, question.Short[i].Type.String(), xuexitongApi.ExamTurn{
			XueXShortQue: question.Short[i],
		})
		answer(question.Short[i].Qid, question.Short[i].Type.String(), question.Short[i].Text, nil, &question.Short[i], message)
	}
	for i := range question.TermExplanation {
		message := aggregation.AIProblemMessage(question.Title, question.TermExplanation[i].Type.String(), xuexitongApi.ExamTurn{
			XueXTermExplanationQue: question.TermExplanation[i],
		})
		answer(question.TermExplanation[i].Qid, question.TermExplanation[i].Type.String(), question.TermExplanation[i].Text, nil, &question.TermExplanation[i], message)
	}
	for i := range question.Essay {
		message := aggregation.AIProblemMessage(question.Title, question.Essay[i].Type.String(), xuexitongApi.ExamTurn{
			XueXEssayQue: question.Essay[i],
		})
		answer(question.Essay[i].Qid, question.Essay[i].Type.String(), question.Essay[i].Text, nil, &question.Essay[i], message)
	}
	for i := range question.Matching {
		message := aggregation.AIProblemMessage(question.Title, question.Matching[i].Type.String(), xuexitongApi.ExamTurn{
			XueXMatchingQue: question.Matching[i],
		})
		answer(question.Matching[i].Qid, question.Matching[i].Type.String(), question.Matching[i].Text, question.Matching[i].Selects, &question.Matching[i], message)
	}
	for i := range question.Other {
		message := aggregation.AIProblemMessage(question.Title, question.Other[i].Type.String(), xuexitongApi.ExamTurn{
			XueXOtherQue: question.Other[i],
		})
		answer(question.Other[i].Qid, question.Other[i].Type.String(), question.Other[i].Text, nil, &question.Other[i], message)
	}
	if validationErr := validateChapterWorkAnswers(question); validationErr != nil {
		activity.log("章节测试答案校验: valid=false reason=" + validationErr.Error())
		answerErrors = append(answerErrors, validationErr)
	} else {
		activity.log("章节测试答案校验: valid=true")
		for _, item := range question.Choice {
			activity.log(fmt.Sprintf("章节测试标准化答案: qid=%s type=%s answer=%v", item.Qid, item.Type.String(), item.Answers))
		}
		for _, item := range question.Judge {
			activity.log(fmt.Sprintf("章节测试标准化答案: qid=%s type=%s answer=%v", item.Qid, item.Type.String(), item.Answers))
		}
	}
	if len(answerErrors) > 0 {
		return fmt.Errorf("%w: %v", errIncompleteChapterWorkAnswer, errors.Join(answerErrors...))
	}
	return nil
}

func validateChapterWorkAnswers(question *xuexitongApi.Question) error {
	for i := range question.Choice {
		answers, err := normalizeChapterAnswer(&question.Choice[i], question.Choice[i].Answers)
		if err == nil {
			question.Choice[i].Answers = answers
		}
	}
	for i := range question.Judge {
		answers, err := normalizeChapterAnswer(&question.Judge[i], question.Judge[i].Answers)
		if err == nil {
			question.Judge[i].Answers = answers
		}
	}
	var validationErrors []error
	for i := range question.Choice {
		if _, err := normalizeChapterAnswer(&question.Choice[i], question.Choice[i].Answers); err != nil {
			validationErrors = append(validationErrors, err)
		}
	}
	for i := range question.Judge {
		if _, err := normalizeChapterAnswer(&question.Judge[i], question.Judge[i].Answers); err != nil {
			validationErrors = append(validationErrors, err)
		}
	}
	for i := range question.Choice {
		item := &question.Choice[i]
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("选择题缺少题号"))
		}
		if len(item.Options) == 0 {
			validationErrors = append(validationErrors, fmt.Errorf("选择题 %s 缺少选项", item.Qid))
		}
		answers := nonEmptyStrings(item.Answers)
		if item.Type == qcore.SingleChoice && len(answers) != 1 {
			validationErrors = append(validationErrors, fmt.Errorf("单选题 %s 需要且只能有一个答案", item.Qid))
			continue
		}
		if item.Type == qcore.MultipleChoice && len(answers) == 0 {
			validationErrors = append(validationErrors, fmt.Errorf("多选题 %s 缺少答案", item.Qid))
			continue
		}
		item.Answers = answers
	}
	for i := range question.Judge {
		item := &question.Judge[i]
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("判断题缺少题号"))
		}
		answers := nonEmptyStrings(item.Answers)
		if len(answers) != 1 {
			validationErrors = append(validationErrors, fmt.Errorf("判断题 %s 需要且只能有一个答案", item.Qid))
			continue
		}
		item.Answers = answers
	}
	for _, item := range question.Fill {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("填空题缺少题号"))
		}
	}
	for _, item := range question.Short {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("简答题缺少题号"))
		}
	}
	for _, item := range question.TermExplanation {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("名词解释题缺少题号"))
		}
	}
	for _, item := range question.Essay {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("论述题缺少题号"))
		}
	}
	for _, item := range question.Matching {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("匹配题缺少题号"))
		}
	}
	for _, item := range question.Other {
		if strings.TrimSpace(item.Qid) == "" {
			validationErrors = append(validationErrors, errors.New("题目缺少题号"))
		}
	}
	if hasUnansweredChapterQuestion(question) {
		validationErrors = append(validationErrors, errors.New("仍有题目答案为空"))
	}
	return errors.Join(validationErrors...)
}

func isTerminalChapterWorkSubmitError(err error) bool {
	if err == nil {
		return false
	}
	if strings.Contains(err.Error(), "触发验证码") {
		return true
	}
	var remoteErr *xuexitongApi.RemoteError
	if errors.As(err, &remoteErr) {
		return remoteErr.StatusCode >= 400 && remoteErr.StatusCode < 500 && remoteErr.StatusCode != 408 && remoteErr.StatusCode != 429
	}
	return false
}

func ensureQuestionAnswerMaps(question *xuexitongApi.Question) {
	if question == nil {
		return
	}
	for i := range question.Short {
		if question.Short[i].OpFromAnswer == nil {
			question.Short[i].OpFromAnswer = map[string][]string{}
		}
	}
	for i := range question.TermExplanation {
		if question.TermExplanation[i].OpFromAnswer == nil {
			question.TermExplanation[i].OpFromAnswer = map[string][]string{}
		}
	}
	for i := range question.Essay {
		if question.Essay[i].OpFromAnswer == nil {
			question.Essay[i].OpFromAnswer = map[string][]string{}
		}
	}
	for i := range question.Other {
		if question.Other[i].OpFromAnswer == nil {
			question.Other[i].OpFromAnswer = map[string][]string{}
		}
	}
}

func hasUnansweredChapterQuestion(question *xuexitongApi.Question) bool {
	if question == nil {
		return false
	}
	for _, item := range question.Choice {
		if len(nonEmptyStrings(item.Answers)) == 0 {
			return true
		}
	}
	for _, item := range question.Judge {
		if len(nonEmptyStrings(item.Answers)) == 0 {
			return true
		}
	}
	for _, item := range question.Fill {
		if len(nonEmptyStrings(item.OpFromAnswer)) == 0 {
			return true
		}
	}
	for _, item := range question.Short {
		if answerMapEmpty(item.OpFromAnswer) {
			return true
		}
	}
	for _, item := range question.TermExplanation {
		if answerMapEmpty(item.OpFromAnswer) {
			return true
		}
	}
	for _, item := range question.Essay {
		if answerMapEmpty(item.OpFromAnswer) {
			return true
		}
	}
	for _, item := range question.Matching {
		if len(nonEmptyStrings(item.Answers)) == 0 {
			return true
		}
	}
	for _, item := range question.Other {
		if answerMapEmpty(item.OpFromAnswer) {
			return true
		}
	}
	return false
}

func answerMapEmpty(values map[string][]string) bool {
	if len(values) == 0 {
		return true
	}
	for _, answers := range values {
		if len(nonEmptyStrings(answers)) > 0 {
			return false
		}
	}
	return true
}

func nonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, value)
		}
	}
	return result
}

func hasAnswerableChapterQuestion(question *xuexitongApi.Question) bool {
	if question == nil {
		return false
	}
	return len(question.Choice) > 0 ||
		len(question.Judge) > 0 ||
		len(question.Fill) > 0 ||
		len(question.Short) > 0 ||
		len(question.TermExplanation) > 0 ||
		len(question.Essay) > 0 ||
		len(question.Matching) > 0 ||
		len(question.Other) > 0
}

func normalizeChapterAnswer(setter xuexitongApi.AnswerSetter, answers []string) ([]string, error) {
	if len(answers) == 0 {
		return nil, errors.New("答案为空")
	}
	normalized := append([]string(nil), answers...)
	for i := range normalized {
		normalized[i] = strings.TrimSpace(normalized[i])
		if normalized[i] == "" {
			return nil, errors.New("答案含空项")
		}
	}
	switch item := setter.(type) {
	case *xuexitongApi.ChoiceQue:
		if item.Type == qcore.SingleChoice && len(normalized) != 1 {
			return nil, errors.New("单选题需要且只能有一个答案")
		}
		seen := map[string]bool{}
		keys := make([]string, 0, len(item.Options))
		for key := range item.Options {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) == 0 {
			return nil, errors.New("选择题没有选项")
		}
		options := make([]string, 0, len(keys))
		for _, key := range keys {
			options = append(options, item.Options[key])
		}
		for i, answer := range normalized {
			key, ok := qcore.OptionKey(answer, options)
			if !ok {
				return nil, fmt.Errorf("选择题答案 %q 无法匹配选项，可用选项: %s", answer, strings.Join(keys, ","))
			}
			matched := item.Options[key]
			if seen[matched] {
				return nil, errors.New("选择题答案重复")
			}
			seen[matched] = true
			normalized[i] = matched
		}
	case *xuexitongApi.JudgeQue:
		if len(normalized) != 1 {
			return nil, errors.New("判断题需要且只能有一个答案")
		}
		switch strings.ToLower(normalized[0]) {
		case "正确", "对", "是", "√", "true":
			normalized[0] = "正确"
		case "错误", "错", "否", "×", "false":
			normalized[0] = "错误"
		default:
			return nil, errors.New("判断题答案无法映射为正确或错误")
		}
	case *xuexitongApi.FillQue:
		if len(item.OpFromAnswer) > 0 && len(normalized) != len(item.OpFromAnswer) {
			return nil, fmt.Errorf("填空题需要 %d 个答案，实际 %d 个", len(item.OpFromAnswer), len(normalized))
		}
	}
	return normalized, nil
}
