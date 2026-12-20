package activity

import (
	"context"
	"errors"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) defaultRunCourseWork(ctx context.Context, session *workerSession, course *aggregation.Course, state runProgressState) runProgressState {
	works, err := coursepkg.PullWorkListContext(ctx, session.remoteSession, *course)
	if err != nil {
		activity.logCourse(course, "拉取课程作业列表失败: "+err.Error())
		state.total++
		state.failed++
		activity.reportCourseUnitProgress(course, "课程作业", "课程作业列表", state, "拉取课程作业列表失败")
		return state
	}
	runnable := make([]aggregation.Work, 0, len(works))
	for _, work := range works {
		if isRunnableWork(work) && activity.allowsItem(course.Key, coursepkg.WorkID(course.Key, work)) {
			runnable = append(runnable, work)
		}
	}
	state.total += len(runnable)
	if len(runnable) == 0 {
		activity.logCourse(course, "没有需要处理的课程作业")
		return state
	}
	activity.reportProgress(ProgressUpdate{
		CourseKey:       course.Key,
		TotalUnits:      state.total,
		CompletedUnits:  state.completed,
		FailedUnits:     state.failed,
		UnresolvedUnits: state.unresolved,
		CurrentCourse:   course.CourseName,
		CurrentKind:     "课程作业",
		ClearChapter:    true,
		Message:         "发现课程作业",
	})
	for i := range runnable {
		if err := ctx.Err(); err != nil {
			return state
		}
		work := runnable[i]
		if err := activity.executeCourseWork(ctx, session, course, &work); err != nil && ctx.Err() == nil {
			state.failed++
			activity.log(fmt.Sprintf("[%s][课程作业][%s] 作业处理失败: %s", course.CourseName, work.Name, err.Error()))
		} else if err == nil {
			state.completed++
		}
	}
	return state
}

func (activity *XXTActivity) runCourseWorkWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course, state runProgressState) (any, error) {
	value, err := executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
		return aggregation.ListWorksContext(jobCtx, worker.remoteSession, *course)
	})
	if err != nil {
		activity.logCourse(course, "拉取课程作业列表失败: "+err.Error())
		state.total++
		state.failed++
		return state, nil
	}
	works := value.([]aggregation.Work)
	units := make([]taskUnit, 0, len(works))
	seen := map[string]struct{}{}
	for i := range works {
		work := works[i]
		itemID := coursepkg.WorkID(course.Key, work)
		if !activity.allowsItem(course.Key, itemID) {
			continue
		}
		seen[itemID] = struct{}{}
		unit := taskUnit{Key: itemID, Meta: taskMeta{ItemID: itemID, CourseKey: course.Key, CourseName: course.CourseName, Kind: "课程作业", Title: work.Name}, Run: func(jobCtx context.Context, worker *workerSession) error {
			return activity.executeCourseWork(jobCtx, worker, course, &work)
		}}
		units = append(units, activity.prepareListedUnit(course, unit, work.Status, isRunnableWork(work)))
	}
	state = activity.markMissingListedTargets(course, seen, "课程作业", state)
	state.total += len(units)
	result := activity.executeBatchSerialWithExecutor(ctx, executor, course, units, batchProgressState{courseKey: course.Key, courseName: course.CourseName, discoveredTotal: state.total, completedBefore: state.completed, failedBefore: state.failed, unresolvedBefore: state.unresolved})
	state.completed += len(result.completed)
	state.failed += len(result.failed) + len(result.terminalFailed)
	state.unresolved += len(result.unfinished)
	return state, result.err
}

func isRunnableWork(work aggregation.Work) bool {
	return coursepkg.WorkRunnable(work)
}

const (
	maxRemoteQuestionTotal      = 300
	maxExamSubmitDelayMinutes   = 60
	maxExamSubmitDelayHumanText = "1小时"
)

func (activity *XXTActivity) executeCourseWork(ctx context.Context, session *workerSession, course *aggregation.Course, work *aggregation.Work) error {
	if err := activity.coursesCustom().ValidateSubmitStrategies(); err != nil {
		return terminalTaskError(err)
	}
	unitID := coursepkg.WorkID(course.Key, *work)
	checkpoint, hasCheckpoint := activity.unitCheckpoint(unitID)
	if hasCheckpoint && checkpoint.PendingWrite {
		if checkpoint.Stage != "submitting" {
			return unfinishedTaskError(errors.New("作业逐题保存结果待确认，已停止自动重放"))
		}
		confirmed, checkErr := confirmRemoteWorkWrite(ctx, session.remoteSession, course, work)
		if confirmed {
			return activity.clearUnitCheckpoint(unitID)
		}
		if checkErr != nil {
			return unfinishedTaskError(fmt.Errorf("待确认作业写入的远端状态查询失败: %w", checkErr))
		}
		return unfinishedTaskError(errors.New("作业写入结果待确认，已停止自动重放"))
	}
	if !hasCheckpoint {
		checkpoint = UnitExecutionCheckpoint{UnitID: unitID, Kind: "work", Stage: "entering"}
		if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(fmt.Errorf("保存作业检查点失败，已阻止处理: %w", err))
		}
	}
	forceSubmit := shouldForceSubmitWorkBeforeDeadline(work, activity.coursesCustom())
	saveOnly := !shouldSubmitAnsweredQuestion(activity.workAutoSubmit()) && !forceSubmit
	if saveOnly {
		if err := aggregation.OpenWorkForSaveContext(ctx, session.remoteSession, work); err != nil {
			if strings.Contains(err.Error(), "已过时效") {
				return terminalTaskError(fmt.Errorf("作业已过时效，未完成: %w", err))
			}
			return err
		}
	} else if err := aggregation.OpenWorkContext(ctx, session.remoteSession, work); err != nil {
		if strings.Contains(err.Error(), "已过时效") {
			return terminalTaskError(fmt.Errorf("作业已过时效，未完成: %w", err))
		}
		return err
	}
	if checkpoint.HasConfirmedQuestion && checkpoint.AnswerID != work.AnswerId {
		return unfinishedTaskError(errors.New("作业答题记录已变化，不能安全续跑"))
	}
	checkpoint.AnswerID = work.AnswerId
	checkpoint.Stage = "answering"
	if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
		return unfinishedTaskError(fmt.Errorf("保存作业答题记录检查点失败，已阻止写入: %w", err))
	}
	if work.QuestionTotal <= 0 {
		return unfinishedTaskError(errors.New("作业无题目，无法确认完成"))
	}
	if checkpoint.HasConfirmedQuestion && checkpoint.LastConfirmedQuestion >= work.QuestionTotal-1 {
		return activity.clearUnitCheckpoint(unitID)
	}
	if err := validateRemoteQuestionTotal("作业", work.QuestionTotal); err != nil {
		return err
	}
	encRetries := 0
	for i := 0; i < work.QuestionTotal; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if checkpoint.HasConfirmedQuestion && i <= checkpoint.LastConfirmedQuestion {
			continue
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

		submit := (shouldSubmitAnsweredQuestion(activity.workAutoSubmit()) || forceSubmit) && i == work.QuestionTotal-1
		actionName := submitActionName("作业", submit)
		writeCheckpoint := checkpoint
		writeCheckpoint.Stage = "saving"
		writeCheckpoint.QuestionIndex = i
		writeCheckpoint.PendingWrite = true
		if submit {
			writeCheckpoint.Stage = "submitting"
		}
		if err := activity.saveUnitCheckpoint(writeCheckpoint); err != nil {
			return unfinishedTaskError(fmt.Errorf("保存作业写入检查点失败，已阻止请求: %w", err))
		}
		clearPending := func() error {
			writeCheckpoint.PendingWrite = false
			writeCheckpoint.Stage = "answering"
			if err := activity.saveUnitCheckpoint(writeCheckpoint); err != nil {
				return unfinishedTaskError(fmt.Errorf("作业明确失败后清理检查点失败: %w", err))
			}
			return nil
		}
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
			if err := clearPending(); err != nil {
				return err
			}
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
			writeCheckpoint.PendingWrite = true
			writeCheckpoint.Stage = "saving"
			if submit {
				writeCheckpoint.Stage = "submitting"
			}
			if err := activity.saveUnitCheckpoint(writeCheckpoint); err != nil {
				return unfinishedTaskError(err)
			}
			return nil
		})
		if err != nil {
			if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) {
				return unfinishedTaskError(fmt.Errorf("第 %d 题写入结果待确认，已停止自动重放: %w", i+1, err))
			}
			if clearErr := clearPending(); clearErr != nil {
				return clearErr
			}
			return fmt.Errorf("第 %d 题%s失败: %w", i+1, actionName, err)
		}
		success, decodeErr := decodeSubmitSuccess(answerResponseBody, !submit)
		if decodeErr != nil {
			return unfinishedTaskError(fmt.Errorf("%w: 第 %d 题%s响应无法确认: %v", xuexitongApi.ErrRemoteWriteOutcomeUnknown, i+1, actionName, decodeErr))
		}
		if !success {
			if clearErr := clearPending(); clearErr != nil {
				return clearErr
			}
			return fmt.Errorf("第 %d 题%s失败: %s", i+1, actionName, answerResponseBody)
		}
		checkpoint = writeCheckpoint
		checkpoint.Stage = "answering"
		checkpoint.PendingWrite = false
		checkpoint.LastConfirmedQuestion = i
		checkpoint.HasConfirmedQuestion = true
		if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(fmt.Errorf("作业写入已返回但检查点更新失败，结果待确认: %w", err))
		}
		activity.log(fmt.Sprintf("[%s][课程作业][%s] 第 %d/%d 题%s结果: %s", course.CourseName, work.Name, i+1, work.QuestionTotal, actionName, summarizeRemoteResponse(answerResponseBody, nil)))
	}
	return activity.clearUnitCheckpoint(unitID)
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

func confirmRemoteWorkWrite(ctx context.Context, remoteSession *xuexitongApi.Session, course *aggregation.Course, work *aggregation.Work) (bool, error) {
	items, err := aggregation.ListWorksContext(ctx, remoteSession, *course)
	if err != nil {
		return false, err
	}
	wantID := coursepkg.WorkID(course.Key, *work)
	for _, item := range items {
		if coursepkg.WorkID(course.Key, item) == wantID {
			return remoteTaskWriteStatusConfirmed(item.Status), nil
		}
	}
	return false, nil
}
