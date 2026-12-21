package activity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

const maxEncReloginRetries = 2

var (
	loginForEncRecovery     = xxt.Login
	listWorksForEncRecovery = aggregation.ListWorksContext
	openWorkForEncRecovery  = aggregation.OpenWorkContext
	listExamsForEncRecovery = aggregation.ListExamsContext
	openExamForEncRecovery  = aggregation.OpenExamContext
)

func retryEncWrite(ctx context.Context, retries *int, write func() (string, error), recoverSession func() error) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		report, err := write()
		if !errors.Is(err, xxtapi.ErrEncRejected) || errors.Is(err, xxtapi.ErrRemoteWriteOutcomeUnknown) || *retries >= maxEncReloginRetries {
			return report, err
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		*retries += 1
		if err := recoverSession(); err != nil {
			return report, err
		}
	}
}

func reloginAfterEncError(ctx context.Context, session *workerSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if session == nil || session.remoteSession == nil || strings.TrimSpace(session.remoteSession.Password) == "" {
		return errors.New("enc error 恢复缺少密码，无法重新登录")
	}
	fresh := session.remoteSession.Clone()
	fresh.SetCookies(nil)
	fresh.JsonContent = nil
	if err := loginForEncRecovery(ctx, fresh); err != nil {
		return fmt.Errorf("enc error 后重新登录失败: %w", err)
	}
	session.remoteSession = fresh
	return nil
}

func refreshWorkAfterEncError(ctx context.Context, session *workerSession, course *aggregation.Course, work *aggregation.Work) error {
	if err := reloginAfterEncError(ctx, session); err != nil {
		return err
	}
	items, err := listWorksForEncRecovery(ctx, session.remoteSession, *course)
	if err != nil {
		return fmt.Errorf("重登后刷新作业列表失败: %w", err)
	}
	for _, item := range items {
		if item.TaskRefId == "" || item.TaskRefId != work.TaskRefId || item.CourseId != work.CourseId || item.ClazzId != work.ClazzId {
			continue
		}
		if remoteTaskWriteStatusConfirmed(item.Status) || !coursepkg.WorkRunnable(item) {
			return unfinishedTaskError(errors.New("重登后作业状态已变化，已停止自动重放"))
		}
		if err := openWorkForEncRecovery(ctx, session.remoteSession, &item); err != nil {
			return err
		}
		if err := validateEncRecoveryRecord(work.AnswerId, item.AnswerId, work.QuestionTotal, item.QuestionTotal); err != nil {
			return err
		}
		*work = item
		return nil
	}
	return unfinishedTaskError(errors.New("重登后未找到原作业，已停止自动重放"))
}

func refreshExamAfterEncError(ctx context.Context, session *workerSession, course *aggregation.Course, exam *aggregation.Exam) error {
	if err := reloginAfterEncError(ctx, session); err != nil {
		return err
	}
	items, err := listExamsForEncRecovery(ctx, session.remoteSession, *course)
	if err != nil {
		return fmt.Errorf("重登后刷新考试列表失败: %w", err)
	}
	for _, item := range items {
		if item.TaskRefId == "" || item.TaskRefId != exam.TaskRefId || item.CourseId != exam.CourseId || item.ClazzId != exam.ClazzId {
			continue
		}
		if remoteTaskWriteStatusConfirmed(item.Status) || !coursepkg.ExamRunnable(item) {
			return unfinishedTaskError(errors.New("重登后考试状态已变化，已停止自动重放"))
		}
		if exam.Params != nil {
			if item.Params == nil {
				item.Params = map[string]string{}
			}
			for _, key := range []string{"code", "examCode"} {
				if item.Params[key] == "" {
					item.Params[key] = exam.Params[key]
				}
			}
		}
		if err := openExamForEncRecovery(ctx, session.remoteSession, &item); err != nil {
			return err
		}
		if err := validateEncRecoveryRecord(exam.AnswerId, item.AnswerId, exam.QuestionTotal, item.QuestionTotal); err != nil {
			return err
		}
		*exam = item
		return nil
	}
	return unfinishedTaskError(errors.New("重登后未找到原考试，已停止自动重放"))
}

func validateEncRecoveryRecord(previous, refreshed string, previousTotal, refreshedTotal int) error {
	if previous == "" || previous != refreshed || previousTotal <= 0 || previousTotal != refreshedTotal {
		return unfinishedTaskError(errors.New("重登后答题记录或题数已变化，已停止自动重放"))
	}
	return nil
}

func reuseEncRecoveryAnswer(previousID, refreshedID, previousType, refreshedType string, previous question.Question, refreshed *question.Question) error {
	if previousID == "" || previousID != refreshedID || previousType != refreshedType || previous.Content != refreshed.Content || !slices.Equal(previous.Options, refreshed.Options) {
		return unfinishedTaskError(errors.New("重登后当前题目或选项已变化，已停止自动重放"))
	}
	refreshed.Answers = slices.Clone(previous.Answers)
	return nil
}
