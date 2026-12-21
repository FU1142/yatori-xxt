package activity

import (
	"context"
	"errors"
	"fmt"

	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func confirmRemoteExamWrite(ctx context.Context, remoteSession *xuexitongApi.Session, course *aggregation.Course, exam *aggregation.Exam) (bool, error) {
	items, err := aggregation.ListExamsContext(ctx, remoteSession, *course)
	if err != nil {
		return false, err
	}
	wantID := coursepkg.ExamID(course.Key, *exam)
	for _, item := range items {
		if coursepkg.ExamID(course.Key, item) == wantID {
			return remoteTaskWriteStatusConfirmed(item.Status), nil
		}
	}
	return false, nil
}

func (activity *XXTActivity) listExams(ctx context.Context, worker *workerSession, course *aggregation.Course) (scanResult, error) {
	items, err := aggregation.ListExamsContext(ctx, worker.remoteSession, *course)
	if err != nil {
		return scanResult{}, fmt.Errorf("拉取考试列表失败: %w", err)
	}
	var result scanResult
	for _, item := range items {
		id := coursepkg.ExamID(course.Key, item)
		result.units = append(result.units, taskUnit{Meta: taskMeta{ItemID: id, CourseName: course.CourseName, Kind: "考试", Title: item.Name}, Run: func(ctx context.Context, worker *workerSession) error {
			if remoteTaskWriteStatusConfirmed(item.Status) {
				return nil
			}
			if !coursepkg.ExamRunnable(item) {
				return fmt.Errorf("无法处理，学习通状态: %s", item.Status)
			}
			return activity.executeExam(ctx, worker, course, &item)
		}})
	}
	return result, nil
}

func (activity *XXTActivity) executeExam(ctx context.Context, session *workerSession, course *aggregation.Course, exam *aggregation.Exam) error {
	if err := activity.Batch.ValidateSubmitStrategies(); err != nil {
		return noCardRefresh(err)
	}
	saveOnly := !shouldSubmitAnsweredQuestion(activity.Batch.ExamAutoSubmit)
	if err := aggregation.OpenExamContext(ctx, session.remoteSession, exam); err != nil {
		if errors.Is(err, aggregation.ErrExamCompleted) {
			return nil
		}
		return err
	}
	if exam.QuestionTotal <= 0 {
		return noCardRefresh(errors.New("考试无题目，无法确认完成"))
	}
	if err := validateRemoteQuestionTotal("考试", exam.QuestionTotal); err != nil {
		return err
	}
	encRetries := 0
	stage := "saving"
	recoverEncSession := func() error {
		activity.log(fmt.Sprintf("[%s][考试][%s] %s响应 enc error，清会话重登并重试 %d/%d", course.CourseName, exam.Name, stage, encRetries, maxEncReloginRetries))
		return refreshExamAfterEncError(ctx, session, course, exam)
	}
	handleWriteError := func(err error) error {
		if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) {
			confirmed, checkErr := confirmRemoteExamWrite(ctx, session.remoteSession, course, exam)
			if confirmed {
				return nil
			}
			if checkErr != nil {
				return noCardRefresh(fmt.Errorf("%w；远端考试状态查询失败: %v", err, checkErr))
			}
			return noCardRefresh(fmt.Errorf("%w；考试写入结果待确认，已停止自动重放", err))
		}
		return err
	}
	for i := 0; i < exam.QuestionTotal; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		question, err := exam.FetchExamQuestionContext(ctx, session.remoteSession, i)
		if err != nil {
			return err
		}
		if err = activity.writeExamQuestionForAI(ctx, session.remoteSession, course, exam, &question, i+1); err != nil {
			return err
		}
		responseBody, err := retryEncWrite(ctx, &encRetries, func() (string, error) {
			return session.remoteSession.SaveExamAnswerContext(ctx, &question.ExamAnswer)
		}, func() error {
			if err := recoverEncSession(); err != nil {
				return err
			}
			freshQuestion, err := exam.FetchExamQuestionContext(ctx, session.remoteSession, i)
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
			return handleWriteError(err)
		}
		if err = exam.ApplySubmitResponse(responseBody); err != nil {
			return noCardRefresh(err)
		}
		activity.log(fmt.Sprintf("[%s][考试][%s] 第 %d/%d 题已保存", course.CourseName, exam.Name, i+1, exam.QuestionTotal))
		if i+1 < exam.QuestionTotal && !sleepContextForExam(ctx, randomDelay(3, 10)) {
			return ctx.Err()
		}
	}
	if saveOnly {
		return nil
	}
	stage = "submitting"
	responseBody, err := retryEncWrite(ctx, &encRetries, func() (string, error) {
		return exam.FinalSubmitContext(ctx, session.remoteSession)
	}, func() error {
		if err := recoverEncSession(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return handleWriteError(err)
	}
	activity.log(fmt.Sprintf("[%s][考试][%s] 交卷结果: %s", course.CourseName, exam.Name, summarizeRemoteResponse(responseBody, nil)))
	return nil
}
