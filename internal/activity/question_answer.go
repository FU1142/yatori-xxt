package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

type aiQuestionContext interface {
	GetQuestion() qcore.Question
	GetQType() qcore.QType
	SetAnswers([]string)
	DecodeExternalAIAnswer(raw string) ([]string, error)
	WriteInternalAIAnswer(remoteSession *xuexitongApi.Session) error
}

type workQuestionContext struct {
	question *aggregation.WorkQuestion
}

func (w *workQuestionContext) GetQuestion() qcore.Question {
	return w.question.Question
}

func (w *workQuestionContext) GetQType() qcore.QType {
	return w.question.QType
}

func (w *workQuestionContext) SetAnswers(answers []string) {
	w.question.Question.Answers = answers
}

func (w *workQuestionContext) DecodeExternalAIAnswer(raw string) ([]string, error) {
	return aggregation.DecodeWorkAIAnswer(w.question.QType, raw)
}

func (w *workQuestionContext) WriteInternalAIAnswer(remoteSession *xuexitongApi.Session) error {
	return safeWriteWorkQuestionForXXTAI(remoteSession, w.question)
}

type examQuestionContext struct {
	question *aggregation.ExamQuestion
}

func (e *examQuestionContext) GetQuestion() qcore.Question {
	return e.question.Question
}

func (e *examQuestionContext) GetQType() qcore.QType {
	return e.question.QType
}

func (e *examQuestionContext) SetAnswers(answers []string) {
	e.question.Question.Answers = answers
}

func (e *examQuestionContext) DecodeExternalAIAnswer(raw string) ([]string, error) {
	var answers []string
	if err := json.Unmarshal([]byte(qcore.NormalizeJSONAnswerContent(raw)), &answers); err != nil {
		return nil, fmt.Errorf("外部 AI 回复不是 JSON 字符串数组: %w", err)
	}
	if len(nonEmptyStrings(answers)) == 0 {
		return nil, errors.New("外部 AI 回复答案为空")
	}
	return answers, nil
}

func (e *examQuestionContext) WriteInternalAIAnswer(remoteSession *xuexitongApi.Session) error {
	return safeWriteExamQuestionForXXTAI(remoteSession, e.question)
}

func (activity *XXTActivity) answerQuestionWithAI(ctx context.Context, remoteSession *xuexitongApi.Session, questionCtx aiQuestionContext, isExam bool, logKind, courseName, itemName string, index int) error {
	question := questionCtx.GetQuestion()
	if answers, ok := activity.lookupQuestionBank(ctx, courseBankQuestion(question.Content, questionCtx.GetQType(), question.Options, isExam), fmt.Sprintf("[%s][%s][%s] question=%d", courseName, logKind, itemName, index)); ok {
		questionCtx.SetAnswers(answers)
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if providers := activity.externalAIProviders(); len(providers) > 0 {
		var answers []string
		_, err := qcore.ChatWithResponsesPoolObserved(ctx, providers, qcore.BuildAiQuestionMessage(question), func(raw string) error {
			var parseErr error
			answers, parseErr = questionCtx.DecodeExternalAIAnswer(raw)
			return parseErr
		}, func(attempt qcore.ResponsesAttempt) {
			activity.logDiagnostic(fmt.Sprintf("[%s][%s][%s] 外部 AI 尝试: question=%d provider=%s protocol=%s endpoint=%s attempt=%d http=%d parse_limit_exceeded=%t body=%s error=%s", courseName, logKind, itemName, index, attempt.Provider, attempt.Protocol, attempt.Endpoint, attempt.Number, attempt.StatusCode, attempt.ParseLimitExceeded, attempt.ResponseBody, attempt.Error), attempt.Error)
		})
		if err == nil {
			questionCtx.SetAnswers(answers)
			return nil
		}
		activity.log(fmt.Sprintf("[%s][%s][%s] 外部 AI 全部失败: question=%d error=%s", courseName, logKind, itemName, index, err))
	}
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := questionCtx.WriteInternalAIAnswer(remoteSession); err == nil {
			return nil
		} else {
			activity.log(fmt.Sprintf("[%s][%s][%s] AI 答题失败: question=%d attempt=%d/%d error=%s", courseName, logKind, itemName, index, attempt, maxAttempts, err.Error()))
			if attempt == maxAttempts {
				return fmt.Errorf("第 %d 题自动答题失败（已重试 %d 次）: %w", index, maxAttempts, err)
			}
		}
	}
	return nil
}

func safeWriteWorkQuestionForXXTAI(remoteSession *xuexitongApi.Session, question *aggregation.WorkQuestion) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return question.AnswerQuestionWithAI(remoteSession, question.ClassId, question.CourseId, question.Cpi)
}

func (activity *XXTActivity) writeWorkQuestionForAI(ctx context.Context, remoteSession *xuexitongApi.Session, course *aggregation.Course, work *aggregation.Work, question *aggregation.WorkQuestion, index int) error {
	return activity.answerQuestionWithAI(ctx, remoteSession, &workQuestionContext{question: question}, false, "课程作业", course.CourseName, work.Name, index)
}

func validateRemoteQuestionTotal(kind string, total int) error {
	if total > maxRemoteQuestionTotal {
		return fmt.Errorf("%s题数 %d 超过上限 %d，已停止处理", kind, total, maxRemoteQuestionTotal)
	}
	return nil
}

func safeWriteExamQuestionForXXTAI(remoteSession *xuexitongApi.Session, question *aggregation.ExamQuestion) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return question.AnswerQuestionWithAI(remoteSession, question.ClassId, question.CourseId, question.Cpi)
}

func (activity *XXTActivity) writeExamQuestionForAI(ctx context.Context, remoteSession *xuexitongApi.Session, course *aggregation.Course, exam *aggregation.Exam, question *aggregation.ExamQuestion, index int) error {
	return activity.answerQuestionWithAI(ctx, remoteSession, &examQuestionContext{question: question}, true, "考试", course.CourseName, exam.Name, index)
}
