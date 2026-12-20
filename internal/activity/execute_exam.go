package activity

import (
	"context"
	"errors"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) defaultRunCourseExams(ctx context.Context, session *workerSession, course *aggregation.Course) error {
	state := activity.defaultRunCourseExamUnits(ctx, session, course, runProgressState{})
	if state.failed > 0 {
		return fmt.Errorf("课程考试失败 %d 个", state.failed)
	}
	return ctx.Err()
}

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

func (activity *XXTActivity) defaultRunCourseExamUnits(ctx context.Context, session *workerSession, course *aggregation.Course, state runProgressState) runProgressState {
	exams, err := coursepkg.PullExamListContext(ctx, session.remoteSession, *course)
	if err != nil {
		activity.logCourse(course, "拉取考试列表失败: "+err.Error())
		state.total++
		state.failed++
		activity.reportCourseUnitProgress(course, "考试", "考试列表", state, "拉取考试列表失败")
		return state
	}
	settings := activity.courseSettings(course)
	runnable := make([]aggregation.Exam, 0, len(exams))
	for i := range exams {
		if !settings.allowsExam(exams[i].Name) || !isRunnableExam(exams[i]) || !activity.allowsItem(course.Key, coursepkg.ExamID(course.Key, exams[i])) {
			continue
		}
		runnable = append(runnable, exams[i])
	}
	state.total += len(runnable)
	if len(runnable) == 0 {
		activity.logCourse(course, "没有需要处理的考试")
		return state
	}
	activity.reportProgress(ProgressUpdate{
		CourseKey:       course.Key,
		TotalUnits:      state.total,
		CompletedUnits:  state.completed,
		FailedUnits:     state.failed,
		UnresolvedUnits: state.unresolved,
		CurrentCourse:   course.CourseName,
		CurrentKind:     "考试",
		ClearChapter:    true,
		Message:         "发现课程考试",
	})
	for i := range runnable {
		if err := ctx.Err(); err != nil {
			return state
		}
		exam := runnable[i]
		if err := activity.executeExam(ctx, session, course, &exam); err != nil && ctx.Err() == nil {
			state.failed++
			activity.log(fmt.Sprintf("[%s][考试][%s] 考试处理失败: %s", course.CourseName, exam.Name, err.Error()))
		} else if err == nil {
			state.completed++
		}
	}
	return state
}

func (activity *XXTActivity) runCourseExamsWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course, state runProgressState) (any, error) {
	value, err := executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
		return aggregation.ListExamsContext(jobCtx, worker.remoteSession, *course)
	})
	if err != nil {
		activity.logCourse(course, "拉取考试列表失败: "+err.Error())
		state.total++
		state.failed++
		return state, nil
	}
	exams := value.([]aggregation.Exam)
	settings := activity.courseSettings(course)
	units := make([]taskUnit, 0, len(exams))
	seen := map[string]struct{}{}
	for i := range exams {
		exam := exams[i]
		itemID := coursepkg.ExamID(course.Key, exam)
		if !settings.allowsExam(exam.Name) || !activity.allowsItem(course.Key, itemID) {
			continue
		}
		seen[itemID] = struct{}{}
		unit := taskUnit{Key: itemID, Meta: taskMeta{ItemID: itemID, CourseKey: course.Key, CourseName: course.CourseName, Kind: "考试", Title: exam.Name}, Run: func(jobCtx context.Context, worker *workerSession) error {
			return activity.executeExam(jobCtx, worker, course, &exam)
		}}
		units = append(units, activity.prepareListedUnit(course, unit, exam.Status, isRunnableExam(exam)))
	}
	state = activity.markMissingListedTargets(course, seen, "考试", state)
	state.total += len(units)
	result := activity.executeBatchSerialWithExecutor(ctx, executor, course, units, batchProgressState{courseKey: course.Key, courseName: course.CourseName, discoveredTotal: state.total, completedBefore: state.completed, failedBefore: state.failed, unresolvedBefore: state.unresolved})
	state.completed += len(result.completed)
	state.failed += len(result.failed) + len(result.terminalFailed)
	state.unresolved += len(result.unfinished)
	return state, result.err
}

func isRunnableExam(exam aggregation.Exam) bool {
	return coursepkg.ExamRunnable(exam)
}

func (activity *XXTActivity) executeExam(ctx context.Context, session *workerSession, course *aggregation.Course, exam *aggregation.Exam) error {
	if err := activity.coursesCustom().ValidateSubmitStrategies(); err != nil {
		return terminalTaskError(err)
	}
	unitID := coursepkg.ExamID(course.Key, *exam)
	checkpoint, hasCheckpoint := activity.unitCheckpoint(unitID)
	if hasCheckpoint && checkpoint.PendingWrite {
		confirmed, checkErr := confirmRemoteExamWrite(ctx, session.remoteSession, course, exam)
		if confirmed {
			return activity.clearUnitCheckpoint(unitID)
		}
		if checkErr != nil {
			return unfinishedTaskError(fmt.Errorf("待确认考试写入的远端状态查询失败: %w", checkErr))
		}
		return unfinishedTaskError(errors.New("考试写入结果待确认，已停止自动重放"))
	}
	if !hasCheckpoint {
		checkpoint = UnitExecutionCheckpoint{UnitID: unitID, Kind: "exam", Stage: "entering"}
		if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(fmt.Errorf("保存考试检查点失败，已阻止处理: %w", err))
		}
	}
	saveOnly := !shouldSubmitAnsweredQuestion(activity.coursesCustom().ExamAutoSubmit)
	if err := aggregation.OpenExamContext(ctx, session.remoteSession, exam); err != nil {
		if errors.Is(err, aggregation.ErrExamCompleted) {
			return activity.clearUnitCheckpoint(unitID)
		}
		return err
	}
	if checkpoint.HasConfirmedQuestion && checkpoint.AnswerID != exam.AnswerId {
		return unfinishedTaskError(errors.New("考试答题记录已变化，不能安全续跑"))
	}
	checkpoint.AnswerID = exam.AnswerId
	checkpoint.Stage = "answering"
	if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
		return unfinishedTaskError(err)
	}
	if exam.QuestionTotal <= 0 {
		return unfinishedTaskError(errors.New("考试无题目，无法确认完成"))
	}
	if err := validateRemoteQuestionTotal("考试", exam.QuestionTotal); err != nil {
		return err
	}
	encRetries := 0
	recoverEncSession := func() error {
		checkpoint.PendingWrite = false
		if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(err)
		}
		activity.log(fmt.Sprintf("[%s][考试][%s] %s响应 enc error，清会话重登并重试 %d/%d", course.CourseName, exam.Name, checkpoint.Stage, encRetries, maxEncReloginRetries))
		return refreshExamAfterEncError(ctx, session, course, exam)
	}
	handleWriteError := func(err error) error {
		if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) {
			confirmed, checkErr := confirmRemoteExamWrite(ctx, session.remoteSession, course, exam)
			if confirmed {
				return activity.clearUnitCheckpoint(unitID)
			}
			if checkErr != nil {
				return unfinishedTaskError(fmt.Errorf("%w；远端考试状态查询失败: %v", err, checkErr))
			}
			return unfinishedTaskError(fmt.Errorf("%w；考试写入结果待确认，已停止自动重放", err))
		}
		checkpoint.PendingWrite = false
		if saveErr := activity.saveUnitCheckpoint(checkpoint); saveErr != nil {
			return unfinishedTaskError(saveErr)
		}
		return err
	}
	for i := 0; i < exam.QuestionTotal; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if checkpoint.HasConfirmedQuestion && i <= checkpoint.LastConfirmedQuestion {
			continue
		}
		question, err := exam.FetchExamQuestionContext(ctx, session.remoteSession, i)
		if err != nil {
			return err
		}
		if err = activity.writeExamQuestionForAI(ctx, session.remoteSession, course, exam, &question, i+1); err != nil {
			return err
		}
		checkpoint.Stage = "saving"
		checkpoint.QuestionIndex = i
		checkpoint.PendingWrite = true
		if err = activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(err)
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
			checkpoint.PendingWrite = true
			if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
				return unfinishedTaskError(err)
			}
			return nil
		})
		if err != nil {
			return handleWriteError(err)
		}
		checkpoint.PendingWrite = false
		checkpoint.Stage = "answering"
		checkpoint.LastConfirmedQuestion = i
		checkpoint.HasConfirmedQuestion = true
		if err = activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(fmt.Errorf("考试保存成功但检查点更新失败: %w", err))
		}
		if err = exam.ApplySubmitResponse(responseBody); err != nil {
			return unfinishedTaskError(err)
		}
		activity.log(fmt.Sprintf("[%s][考试][%s] 第 %d/%d 题已保存", course.CourseName, exam.Name, i+1, exam.QuestionTotal))
		if i+1 < exam.QuestionTotal && !sleepContextForExam(ctx, randomDelay(3, 10)) {
			return ctx.Err()
		}
	}
	if saveOnly {
		return activity.clearUnitCheckpoint(unitID)
	}
	checkpoint.Stage = "submitting"
	checkpoint.PendingWrite = true
	if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
		return unfinishedTaskError(err)
	}
	responseBody, err := retryEncWrite(ctx, &encRetries, func() (string, error) {
		return exam.FinalSubmitContext(ctx, session.remoteSession)
	}, func() error {
		if err := recoverEncSession(); err != nil {
			return err
		}
		checkpoint.PendingWrite = true
		if err := activity.saveUnitCheckpoint(checkpoint); err != nil {
			return unfinishedTaskError(err)
		}
		return nil
	})
	if err != nil {
		return handleWriteError(err)
	}
	activity.log(fmt.Sprintf("[%s][考试][%s] 交卷结果: %s", course.CourseName, exam.Name, summarizeRemoteResponse(responseBody, nil)))
	return activity.clearUnitCheckpoint(unitID)
}
