package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) listWorks(ctx context.Context, worker *workerSession, course *aggregation.Course) (scanResult, error) {
	items, err := aggregation.ListWorksContext(ctx, worker.remoteSession, *course)
	if err != nil {
		return scanResult{}, fmt.Errorf("拉取课程作业列表失败: %w", err)
	}
	var result scanResult
	for _, item := range items {
		id := coursepkg.WorkID(course.Key, item)
		result.units = append(result.units, taskUnit{Meta: taskMeta{ItemID: id, CourseName: course.CourseName, Kind: "课程作业", Title: item.Name}, Run: func(ctx context.Context, worker *workerSession) error {
			if remoteTaskWriteStatusConfirmed(item.Status) {
				return nil
			}
			if !coursepkg.WorkRunnable(item) {
				return fmt.Errorf("无法处理，学习通状态: %s", item.Status)
			}
			return activity.executeCourseWork(ctx, worker, course, &item)
		}})
	}
	return result, nil
}

const (
	maxRemoteQuestionTotal      = 300
	maxExamSubmitDelayMinutes   = 60
	maxExamSubmitDelayHumanText = "1小时"
)

func (activity *XXTActivity) executeCourseWork(ctx context.Context, session *workerSession, course *aggregation.Course, work *aggregation.Work) error {
	if err := activity.Batch.ValidateSubmitStrategies(); err != nil {
		return noCardRefresh(err)
	}
	forceSubmit := shouldForceSubmitWorkBeforeDeadline(work, activity.Batch)
	saveOnly := !shouldSubmitAnsweredQuestion(activity.Batch.WorkAutoSubmit) && !forceSubmit
	if saveOnly {
		if err := aggregation.OpenWorkForSaveContext(ctx, session.remoteSession, work); err != nil {
			if strings.Contains(err.Error(), "已过时效") {
				return noCardRefresh(fmt.Errorf("作业已过时效，未完成: %w", err))
			}
			return err
		}
	} else if err := aggregation.OpenWorkContext(ctx, session.remoteSession, work); err != nil {
		if strings.Contains(err.Error(), "已过时效") {
			return noCardRefresh(fmt.Errorf("作业已过时效，未完成: %w", err))
		}
		return err
	}
	if work.QuestionTotal <= 0 {
		return noCardRefresh(errors.New("作业无题目，无法确认完成"))
	}
	if err := validateRemoteQuestionTotal("作业", work.QuestionTotal); err != nil {
		return err
	}
	encRetries := 0
	for i := 0; i < work.QuestionTotal; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		question, err := work.FetchWorkQuestionContext(ctx, session.remoteSession, i)
		if err != nil {
			return fmt.Errorf("拉取第 %d 题失败: %w", i+1, err)
		}
		if err := activity.writeWorkQuestionForAI(ctx, session.remoteSession, course, work, &question, i+1); err != nil {
			return err
		}
		activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d/%d 题答案: questionId=%s type=%s answer=%v", course.CourseName, work.Name, i+1, work.QuestionTotal, question.QuestionId, question.QuestionTypeStr, question.Question.Answers))

		if forceSubmit {
			activity.log(fmt.Sprintf("[%s][课程作业][%s] 作业即将截止，强制提交模式已启用", course.CourseName, work.Name))
		}

		submit := (shouldSubmitAnsweredQuestion(activity.Batch.WorkAutoSubmit) || forceSubmit) && i == work.QuestionTotal-1
		actionName := submitActionName("作业", submit)
		activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d 题保存", course.CourseName, work.Name, i+1))
		answerResponseBody, err := retryEncWrite(ctx, &encRetries, func() (string, error) {
			response, err := submitWorkQuestionWithCaptcha(ctx,
				func() (xuexitongApi.WorkSubmitResponse, error) {
					return question.SaveWorkAnswerContext(ctx, session.remoteSession, submit)
				},
				func() error {
					activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d 题触发图片验证码，调用 OCR 识别", course.CourseName, work.Name, i+1))
					return aggregation.SolveImageCaptchaContext(ctx, session.remoteSession)
				})
			return response.Body, err
		}, func() error {
			activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d 题%s响应 enc error，清会话重登并重试 %d/%d", course.CourseName, work.Name, i+1, actionName, encRetries, maxEncReloginRetries))
			if err := refreshWorkAfterEncError(ctx, session, course, work); err != nil {
				return err
			}
			freshQuestion, err := work.FetchWorkQuestionContext(ctx, session.remoteSession, i)
			if err != nil {
				return err
			}
			if err := reuseEncRecoveryAnswer(question.QuestionId, freshQuestion.QuestionId, question.QuestionTypeCode, freshQuestion.QuestionTypeCode, question.Question, &freshQuestion.Question); err != nil {
				return err
			}
			question = freshQuestion
			return nil
		})
		if err != nil {
			if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) {
				return noCardRefresh(fmt.Errorf("第 %d 题写入结果待确认，已停止自动重放: %w", i+1, err))
			}
			return fmt.Errorf("第 %d 题%s失败: %w", i+1, actionName, err)
		}
		success, decodeErr := decodeSubmitSuccess(answerResponseBody, !submit)
		if decodeErr != nil {
			return noCardRefresh(fmt.Errorf("%w: 第 %d 题%s响应无法确认: %v", xuexitongApi.ErrRemoteWriteOutcomeUnknown, i+1, actionName, decodeErr))
		}
		if !success {
			return fmt.Errorf("第 %d 题%s失败: %s", i+1, actionName, answerResponseBody)
		}
		activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d/%d 题%s结果: %s", course.CourseName, work.Name, i+1, work.QuestionTotal, actionName, summarizeRemoteResponse(answerResponseBody, nil)))
	}
	return nil
}

func submitWorkQuestionWithCaptcha(ctx context.Context, submit func() (xuexitongApi.WorkSubmitResponse, error), passCaptcha func() error) (xuexitongApi.WorkSubmitResponse, error) {
	response, err := submit()
	if !errors.Is(err, xuexitongApi.ErrImageCaptchaRequired) {
		return response, err
	}
	if err := ctx.Err(); err != nil {
		return response, err
	}
	if err := passCaptcha(); err != nil {
		return response, fmt.Errorf("图片验证码识别或校验失败: %w", err)
	}
	return submit()
}
