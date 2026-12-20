package activity

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) runCourse(ctx context.Context, course *aggregation.Course) courseRunResult {
	executor := newTaskExecutor(activity, activity.taskWorkerCount())
	defer executor.close()
	return activity.runCourseWithExecutor(ctx, executor, course)
}

func (activity *XXTActivity) runCourseWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course) courseRunResult {
	return activity.runCourseWithInitialScan(ctx, executor, course, nil)
}

func (activity *XXTActivity) runCourseWithInitialScan(ctx context.Context, executor *taskExecutor, course *aggregation.Course, initialScan *scanResult) courseRunResult {
	if err := activity.validateCourseCanRun(course); err != nil {
		return courseRunResult{err: err}
	}

	courseResult := courseRunResult{ok: true}
	activity.logCourse(course, "正在学习该课程")
	completed := map[string]struct{}{}
	failed := map[string]struct{}{}
	terminalFailed := map[string]struct{}{}
	unresolved := map[string]struct{}{}
	unfinished := map[string]int{}
	settled := map[string]struct{}{}
	discovered := map[string]taskUnit{}
	for key, result := range activity.ResumeUnits[course.Key] {
		if result.Status == "completed" && result.Kind != "课程作业" && result.Kind != "考试" {
			completed[key] = struct{}{}
			settled[key] = struct{}{}
			discovered[key] = taskUnit{Key: key, Meta: taskMeta{ItemID: result.ItemID}}
		}
	}
	progressState := runProgressState{}
	var blocked []blockedNode
	var lastChapters *aggregation.ChapterList
	var pendingDocumentRead []taskUnit
	for round := 0; activity.scansTaskPoints() && round < xxtBlockedRescanRounds; round++ {
		if err := ctx.Err(); err != nil {
			return courseRunResult{err: err}
		}
		completedBeforeRound := len(completed)
		fullScan := len(blocked) == 0
		var scan scanResult
		if initialScan != nil {
			scan = *initialScan
			initialScan = nil
		} else {
			value, err := executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
				return activity.safeScanCourse(jobCtx, worker, course, settled, blocked)
			})
			if err != nil {
				activity.logCourse(course, "扫描课程失败: "+err.Error())
				if len(completed) > 0 || round > 0 {
					unresolved["scan_error:"+course.Key] = struct{}{}
					activity.reportProgress(ProgressUpdate{CourseKey: course.Key, CurrentCourse: course.CourseName,
						UnitResult: &UnitResult{Key: "scan_error:" + course.Key, Title: "课程扫描", Status: "unresolved", Error: err.Error()}})
					for _, unit := range pendingDocumentRead {
						unresolved["pending:"+unit.Key] = struct{}{}
					}
					activity.logCourse(course, fmt.Sprintf("已完成 %d 个任务点，后续扫描失败，剩余任务点无法确认", len(completed)))
					break
				}
				if isChapterDataUnavailable(err) {
					return courseRunResult{err: deferredCourseError{err: err}}
				}
				return courseRunResult{err: err}
			}
			scan = value.(scanResult)
		}
		lastChapters = scan.chapters
		for _, unit := range scan.units {
			discovered[unit.Key] = unit
		}
		if fullScan {
			unresolved = scan.unresolved
			if unresolved == nil {
				unresolved = map[string]struct{}{}
			}
		} else {
			mergeScanIssues(unresolved, scan.unresolved)
		}
		scanUnits := scan.units
		if len(scan.blocked) > 0 {
			scanUnits, pendingDocumentRead = holdDocumentReadUnits(scanUnits, pendingDocumentRead)
			if len(scanUnits) == 0 && len(pendingDocumentRead) > 0 {
				scanUnits = pendingDocumentRead
				pendingDocumentRead = nil
			}
		} else if len(pendingDocumentRead) > 0 {
			scanUnits = mergeDocumentReadUnits(pendingDocumentRead, scanUnits)
			pendingDocumentRead = nil
		}
		batch := make([]taskUnit, 0, len(scanUnits))
		scannedKeys := make(map[string]struct{}, len(scanUnits))
		for _, unit := range scanUnits {
			scannedKeys[unit.Key] = struct{}{}
			if _, exists := settled[unit.Key]; exists {
				continue
			}
			batch = append(batch, unit)
		}
		if len(batch) > 0 {
			batchResult := activity.executeBatchWithExecutor(ctx, executor, course, batch, batchProgressState{
				taskPoints:       true,
				courseKey:        course.Key,
				courseName:       course.CourseName,
				discoveredTotal:  len(discovered),
				completedBefore:  len(completed),
				failedBefore:     len(failed) + len(terminalFailed),
				unresolvedBefore: len(unresolved),
			})
			if batchResult.err != nil {
				return batchResult
			}
			courseResult.deferredUnits += batchResult.deferredUnits
			for key := range batchResult.deferred {
				settled[key] = struct{}{}
			}
			for key := range batchResult.completed {
				completed[key] = struct{}{}
				settled[key] = struct{}{}
				delete(failed, key)
			}
			for key := range batchResult.failed {
				if _, ok := settled[key]; !ok {
					failed[key] = struct{}{}
				}
			}
			for key := range batchResult.terminalFailed {
				terminalFailed[key] = struct{}{}
				settled[key] = struct{}{}
				delete(failed, key)
			}
			for key, nodeID := range batchResult.unfinished {
				unfinished[key] = nodeID
				settled[key] = struct{}{}
				delete(failed, key)
			}
			progressState = runProgressState{total: len(discovered) + len(unresolved), completed: len(completed), failed: len(failed) + len(terminalFailed), unresolved: len(unresolved)}
			activity.reportProgress(ProgressUpdate{
				CourseKey:       course.Key,
				TotalUnits:      progressState.total,
				CompletedUnits:  progressState.completed,
				FailedUnits:     progressState.failed,
				UnresolvedUnits: progressState.unresolved,
				CurrentCourse:   course.CourseName,
				Message:         "任务点批次处理完成",
			})
		}

		blocked = dedupeBlockedNodes(scan.blocked)
		if len(blocked) == 0 {
			for key := range failed {
				if _, ok := scannedKeys[key]; !ok {
					unit := discovered[key]
					if chapterCompleted(lastChapters, unit.Meta.KnowledgeID) {
						completed[key] = struct{}{}
						delete(failed, key)
						activity.reportProgress(ProgressUpdate{CourseKey: course.Key, UnitResult: &UnitResult{Key: key, ItemID: unit.Meta.ItemID, ChapterID: unit.Meta.KnowledgeID, Kind: unit.Meta.Kind, Title: unit.Meta.Title, Status: "completed"}})
					}
				}
			}
		}
		if len(failed) > 0 || len(unresolved) > 0 {
			if round == 0 {
				blocked = nil
				continue
			}
			break
		}
		if len(blocked) == 0 {
			break
		}
		if len(completed) == completedBeforeRound {
			if len(failed) > 0 || len(terminalFailed) > 0 || len(blocked) > 0 {
				break
			}
		}
	}

	for _, unit := range pendingDocumentRead {
		unresolved["pending:"+unit.Key] = struct{}{}
	}
	for _, node := range blocked {
		courseResult.deferredUnits += node.unavailablePoints
		if node.status != "close" {
			unresolved[fmt.Sprintf("blocked:%d", node.nodeID)] = struct{}{}
		}
	}
	for key, previous := range activity.ResumeUnits[course.Key] {
		if previous.Status == "completed" || previous.Kind == "课程作业" || previous.Kind == "考试" || previous.Kind == "" {
			continue
		}
		if _, present := discovered[key]; present {
			continue
		}
		if chapterCompleted(lastChapters, previous.ChapterID) {
			completed[key] = struct{}{}
			previous.Status, previous.Error = "completed", ""
		} else {
			unresolved["previous_missing:"+key] = struct{}{}
			previous.Status, previous.Error = "unresolved", "此前未完成的任务点未出现在本轮扫描中，无法确认完成"
		}
		activity.reportProgress(ProgressUpdate{CourseKey: course.Key, UnitResult: &previous})
	}
	if activity.scansTaskPoints() {
		markMissingTaskTargets(course, activity.User.TaskTargets, discovered, unresolved)
	}
	if ctx.Err() == nil && len(pendingDocumentRead) == 0 && len(blocked) == 0 {
		promoteMissingTaskTargetsAfterCompletePass(course, discovered, completed, unresolved, activity)
	}
	progressState = runProgressState{total: len(discovered) + len(unresolved), completed: len(completed), failed: len(failed) + len(terminalFailed), unresolved: len(unresolved)}
	for _, failures := range []map[string]struct{}{failed, terminalFailed} {
		for key := range failures {
			if executionUnitLabel(discovered[key].Meta.Kind) == "章节任务点" {
				courseResult.failedTaskPoints++
			}
		}
	}
	for key := range unresolved {
		unitKey := strings.TrimPrefix(key, "pending:")
		kind := discovered[unitKey].Meta.Kind
		if previousKey := strings.TrimPrefix(key, "previous_missing:"); previousKey != key {
			kind = activity.ResumeUnits[course.Key][previousKey].Kind
		}
		if executionUnitLabel(kind) == "章节任务点" {
			courseResult.unresolvedTaskPoints++
		}
	}
	if progressState.unresolved > 0 {
		activity.reportCourseUnitProgress(course, "扫描", "课程任务点", progressState, fmt.Sprintf("扫描阶段待人工确认任务点 %d 个", progressState.unresolved))
	}
	if activity.courseWorkEnabled() {
		before := progressState
		value, err := func() (any, error) {
			release, lockErr := activity.acquireWorkExamSlot(ctx)
			if lockErr != nil {
				return nil, lockErr
			}
			defer release()
			if activity.defaultCourseWork {
				return activity.runCourseWorkWithExecutor(ctx, executor, course, progressState)
			}
			return executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
				return activity.runCourseWork(jobCtx, worker, course, progressState), nil
			})
		}()
		if err != nil {
			return courseRunResult{err: err, completed: completed, completedUnits: max(progressState.completed, len(completed))}
		}
		progressState = value.(runProgressState)
		courseResult.failedWorks = max(0, progressState.failed-before.failed)
		courseResult.unresolvedWorks = max(0, progressState.unresolved-before.unresolved)
	}
	if activity.examEnabled() && course.State != 1 {
		before := progressState
		if activity.runCourseExamUnits != nil {
			value, err := func() (any, error) {
				release, lockErr := activity.acquireWorkExamSlot(ctx)
				if lockErr != nil {
					return nil, lockErr
				}
				defer release()
				if activity.defaultCourseExams {
					return activity.runCourseExamsWithExecutor(ctx, executor, course, progressState)
				}
				return executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
					return activity.runCourseExamUnits(jobCtx, worker, course, progressState), nil
				})
			}()
			if err != nil {
				return courseRunResult{err: err, completed: completed, completedUnits: max(progressState.completed, len(completed))}
			}
			progressState = value.(runProgressState)
		} else {
			_, examErr := func() (any, error) {
				release, lockErr := activity.acquireWorkExamSlot(ctx)
				if lockErr != nil {
					return nil, lockErr
				}
				defer release()
				return executor.do(ctx, course, func(jobCtx context.Context, worker *workerSession) (any, error) {
					return nil, activity.runCourseExams(jobCtx, worker, course)
				})
			}()
			if examErr != nil && ctx.Err() == nil {
				activity.logCourse(course, "课程考试处理失败: "+examErr.Error())
				progressState.total++
				progressState.failed++
				activity.reportCourseUnitProgress(course, "考试", "课程考试", progressState, "考试处理失败")
			}
		}
		courseResult.failedExams = max(0, progressState.failed-before.failed)
		courseResult.unresolvedExams = max(0, progressState.unresolved-before.unresolved)
	}
	courseResult.unfinishedUnits = max(courseResult.unfinishedUnits, len(unfinished))
	courseResult.failedUnits = progressState.failed
	courseResult.unresolvedUnits = progressState.unresolved
	courseResult.completed = completed
	courseResult.completedUnits = progressState.completed
	courseResult.failed = failed
	courseResult.terminalFailed = terminalFailed
	courseResult.unfinished = unfinished
	if courseResult.failedUnits > 0 {
		activity.logCourse(course, "课程处理完毕"+courseResult.unitIssueSummary().unitIssueMessage())
	} else if courseResult.unconfirmedCourses > 0 {
		activity.logCourse(course, "课程处理完毕，远端完成状态待确认")
	} else if courseResult.unresolvedUnits > 0 {
		activity.logCourse(course, "课程处理完毕"+courseResult.unitIssueSummary().unitIssueMessage())
	} else if courseResult.unfinishedUnits > 0 {
		activity.logCourse(course, fmt.Sprintf("课程学习完毕，学习通未完成任务点 %d 个", courseResult.unfinishedUnits))
	} else {
		activity.logCourse(course, "课程学习完毕")
	}
	courseResult.err = ctx.Err()
	courseResult.ok = courseResult.err == nil && courseResult.unconfirmedCourses == 0 && courseResult.failedUnits == 0 && courseResult.unresolvedUnits == 0 && courseResult.unfinishedUnits == 0
	return courseResult
}

func (activity *XXTActivity) validateCourseCanRun(course *aggregation.Course) error {
	if !activity.scansTaskPoints() {
		return nil
	}
	if !course.IsStart {
		return errors.New("课程尚未开课，无法开始任务点")
	}
	if course.State == 1 {
		return errors.New("课程已经结束，无法开始任务点")
	}
	return nil
}

func markMissingTaskTargets(course *aggregation.Course, targets []config.TaskTarget, discovered map[string]taskUnit, unresolved map[string]struct{}) {
	if course == nil {
		return
	}
	seen := make(map[string]struct{}, len(discovered))
	for _, unit := range discovered {
		if itemID := strings.TrimSpace(unit.Meta.ItemID); itemID != "" {
			seen[itemID] = struct{}{}
		}
	}
	for _, target := range targets {
		if strings.TrimSpace(target.ClassID) != strings.TrimSpace(course.Key) {
			continue
		}
		for _, itemID := range target.ItemIDs {
			itemID = strings.TrimSpace(itemID)
			if itemID != "" {
				if _, ok := seen[itemID]; !ok {
					unresolved["target_missing:"+itemID] = struct{}{}
				}
			}
		}
	}
}

func promoteMissingTaskTargetsAfterCompletePass(course *aggregation.Course, discovered map[string]taskUnit, completed, unresolved map[string]struct{}, activity *XXTActivity) {
	if course == nil {
		return
	}
	for issue := range unresolved {
		if !strings.HasPrefix(issue, "target_missing:") {
			return
		}
	}
	for issue := range unresolved {
		itemID := strings.TrimPrefix(issue, "target_missing:")
		if itemID == "" {
			continue
		}
		delete(unresolved, issue)
		completed[issue] = struct{}{}
		discovered[issue] = taskUnit{Key: issue, Meta: taskMeta{CourseKey: course.Key, CourseName: course.CourseName, ItemID: itemID, Kind: "任务点", Title: itemID}}
		activity.reportProgress(ProgressUpdate{
			CourseKey:          course.Key,
			CurrentCourse:      course.CourseName,
			CompletedTaskPoint: issue,
			UnitResult: &UnitResult{
				Key:    issue,
				ItemID: itemID,
				Kind:   "任务点",
				Title:  itemID,
				Status: "completed",
			},
		})
	}
}

func holdDocumentReadUnits(units, pending []taskUnit) ([]taskUnit, []taskUnit) {
	ready := make([]taskUnit, 0, len(units))
	seen := make(map[string]struct{}, len(pending)+len(units))
	for _, unit := range pending {
		seen[unit.Key] = struct{}{}
	}
	for _, unit := range units {
		if !unit.DocumentRead {
			ready = append(ready, unit)
			continue
		}
		if _, exists := seen[unit.Key]; exists {
			continue
		}
		pending = append(pending, unit)
		seen[unit.Key] = struct{}{}
	}
	return ready, pending
}

func mergeDocumentReadUnits(pending, units []taskUnit) []taskUnit {
	merged := make([]taskUnit, 0, len(pending)+len(units))
	seen := make(map[string]struct{}, len(pending)+len(units))
	for _, unit := range pending {
		merged = append(merged, unit)
		seen[unit.Key] = struct{}{}
	}
	for _, unit := range units {
		if _, exists := seen[unit.Key]; exists {
			continue
		}
		merged = append(merged, unit)
		seen[unit.Key] = struct{}{}
	}
	return merged
}

type batchProgressState struct {
	taskPoints       bool
	courseKey        string
	courseName       string
	discoveredTotal  int
	completedBefore  int
	failedBefore     int
	unresolvedBefore int
}

type taskUnitExecution struct {
	state taskUnitState
	err   error
}

func (activity *XXTActivity) executeBatchWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course, batch []taskUnit, state batchProgressState) courseRunResult {
	return activity.executeBatchWithExecutorMode(ctx, executor, course, batch, state, false)
}

func (activity *XXTActivity) executeBatchSerialWithExecutor(ctx context.Context, executor *taskExecutor, course *aggregation.Course, batch []taskUnit, state batchProgressState) courseRunResult {
	return activity.executeBatchWithExecutorMode(ctx, executor, course, batch, state, true)
}

func (activity *XXTActivity) executeBatchWithExecutorMode(ctx context.Context, executor *taskExecutor, course *aggregation.Course, batch []taskUnit, state batchProgressState, serial bool) courseRunResult {
	if len(batch) > 0 {
		if err := executor.start(ctx); err != nil {
			return courseRunResult{err: err}
		}
	}
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan executorResult, len(batch))
	completedKeys := map[string]struct{}{}
	failedKeys := map[string]struct{}{}
	terminalFailedKeys := map[string]struct{}{}
	unfinishedKeys := map[string]int{}
	deferredKeys := map[string]struct{}{}
	failureReasons := map[string]string{}
	var resultErr error
	mediaClaims := make(map[int]struct{})

	handleResult := func(result executorResult) {
		unit := batch[result.tag]
		if unit.Serial {
			if _, claimed := mediaClaims[result.tag]; claimed {
				delete(mediaClaims, result.tag)
				<-executor.mediaSlots
			}
		}
		unitState := taskUnitRetryableFailed
		unitErr := result.err
		if execution, ok := result.value.(taskUnitExecution); ok {
			unitState = execution.state
			unitErr = execution.err
		}
		var chapterNotOpened aggregation.ChapterNotOpened
		if state.taskPoints && errors.As(unitErr, &chapterNotOpened) {
			unitState = taskUnitDeferred
		}
		if result.err != nil && !errors.Is(result.err, context.Canceled) {
			activity.log(activity.taskPrefix(unit.Meta) + " 执行失败: " + result.err.Error())
		}
		if state.taskPoints && batchCtx.Err() == nil && ctx.Err() == nil && unitState == taskUnitUnfinished && !errors.Is(unitErr, xuexitongApi.ErrRemoteWriteOutcomeUnknown) && !errors.Is(unitErr, context.Canceled) && !errors.Is(unitErr, context.DeadlineExceeded) && !errors.Is(result.err, context.Canceled) && !errors.Is(result.err, context.DeadlineExceeded) {
			unitState = taskUnitCompleted
			unitErr = nil
		}
		if unitErr != nil && unitState != taskUnitCompleted && unitState != taskUnitDeferred {
			unitKey := fmt.Sprintf("[%s] %s", unit.Meta.Kind, unit.Meta.Title)
			failureReasons[unitKey] = unitErr.Error()
		}
		if errors.Is(unitErr, context.Canceled) {
			return
		}
		resultStatus := "failed"
		switch unitState {
		case taskUnitCompleted:
			resultStatus = "completed"
			completedKeys[unit.Key] = struct{}{}
		case taskUnitTerminalFailed:
			terminalFailedKeys[unit.Key] = struct{}{}
		case taskUnitUnfinished:
			resultStatus = "unresolved"
			if state.taskPoints {
				resultStatus = "unfinished"
			}
			unfinishedKeys[unit.Key] = unit.Meta.KnowledgeID
		case taskUnitDeferred:
			resultStatus = "deferred"
			deferredKeys[unit.Key] = struct{}{}
		default:
			failedKeys[unit.Key] = struct{}{}
		}
		resultMessage := ""
		if unitErr != nil {
			resultMessage = unitErr.Error()
		}
		completedPoint := ""
		if state.taskPoints && unitState == taskUnitCompleted {
			completedPoint = unit.Key
		}
		activity.reportProgress(ProgressUpdate{
			UnitResult:         &UnitResult{Key: unit.Key, ItemID: unit.Meta.ItemID, ChapterID: unit.Meta.KnowledgeID, Kind: unit.Meta.Kind, Title: unit.Meta.Title, Status: resultStatus, Error: resultMessage},
			CompletedTaskPoint: completedPoint,
			CourseKey:          state.courseKey,
			TotalUnits:         state.discoveredTotal,
			CompletedUnits:     state.completedBefore + len(completedKeys),
			FailedUnits:        state.failedBefore + len(failedKeys) + len(terminalFailedKeys),
			UnresolvedUnits:    state.unresolvedBefore,
			CurrentCourse:      state.courseName,
			CurrentChapter:     strings.TrimSpace(unit.Meta.KnowledgeLabel + " " + unit.Meta.KnowledgeName),
			CurrentKind:        unit.Meta.Kind,
			CurrentTitle:       unit.Meta.Title,
			Message:            batchProgressMessage(unitState == taskUnitCompleted, unit.Meta.Kind),
		})
	}

	next := 0
	inFlight := 0
	for next < len(batch) || inFlight > 0 {
		if batchCtx.Err() != nil {
			next = len(batch)
		}
		if next >= len(batch) {
			if inFlight == 0 {
				break
			}
			handleResult(<-results)
			inFlight--
			continue
		}
		if serial && inFlight > 0 {
			handleResult(<-results)
			inFlight--
			continue
		}

		unitIndex := next
		unit := batch[unitIndex]
		mediaClaimed := false
		if unit.Serial {
			select {
			case executor.mediaSlots <- struct{}{}:
				mediaClaimed = true
			case result := <-results:
				handleResult(result)
				inFlight--
				continue
			case <-batchCtx.Done():
				next = len(batch)
				continue
			}
		}
		job := executor.trackJob(executorJob{
			ctx:     batchCtx,
			course:  course,
			tag:     unitIndex,
			results: results,
			work: func(jobCtx context.Context, worker *workerSession) (any, error) {
				unitState, unitErr := activity.runTaskUnit(jobCtx, worker, unit)
				return taskUnitExecution{state: unitState, err: unitErr}, nil
			},
		})
		select {
		case executor.jobs <- job:
			if mediaClaimed {
				mediaClaims[unitIndex] = struct{}{}
			}
			next++
			inFlight++
		case result := <-results:
			job.done()
			if mediaClaimed {
				<-executor.mediaSlots
			}
			handleResult(result)
			inFlight--
		case <-ctx.Done():
			job.done()
			if mediaClaimed {
				<-executor.mediaSlots
			}
			if resultErr == nil {
				resultErr = ctx.Err()
			}
			cancel()
		}
	}
	if resultErr == nil {
		resultErr = ctx.Err()
	}
	result := courseRunResult{
		ok:              ctx.Err() == nil,
		completedUnits:  state.completedBefore + len(completedKeys),
		failedUnits:     len(failedKeys) + len(terminalFailedKeys),
		unfinishedUnits: len(unfinishedKeys),
		deferredUnits:   len(deferredKeys),
		err:             resultErr,
		completed:       completedKeys,
		failed:          failedKeys,
		terminalFailed:  terminalFailedKeys,
		unfinished:      unfinishedKeys,
		deferred:        deferredKeys,
		failureReasons:  failureReasons,
	}
	if len(failureReasons) > 0 {
		topFailures := make([]string, 0, 3)
		count := 0
		for key, reason := range failureReasons {
			if count >= 3 {
				break
			}
			topFailures = append(topFailures, fmt.Sprintf("%s: %s", key, reason))
			count++
		}
		if len(topFailures) > 0 {
			activity.reportProgress(ProgressUpdate{
				CourseKey:       state.courseKey,
				TotalUnits:      state.discoveredTotal,
				CompletedUnits:  state.completedBefore + len(completedKeys),
				FailedUnits:     state.failedBefore + len(failedKeys) + len(terminalFailedKeys),
				UnresolvedUnits: state.unresolvedBefore,
				CurrentCourse:   state.courseName,
				Message:         fmt.Sprintf("批次完成，部分失败: %s", strings.Join(topFailures, "; ")),
			})
		}
	}
	return result
}

func batchProgressMessage(ok bool, kind string) string {
	label := executionUnitLabel(kind)
	if ok {
		return label + "完成"
	}
	return label + "失败"
}

func (activity *XXTActivity) safeScanCourse(ctx context.Context, session *workerSession, course *aggregation.Course, seen map[string]struct{}, blocked []blockedNode) (result scanResult, err error) {
	ctx = aggregation.WithOCRErrorLogger(ctx, func(err error) {
		activity.logError(fmt.Sprintf("[%s] 扫描 OCR 完整诊断", course.CourseName), err)
	})
	ctx = aggregation.WithOCRResultLogger(ctx, func(value string) {
		activity.log(fmt.Sprintf("[%s] 扫描 %s", course.CourseName, value))
	})
	defer func() {
		if r := recover(); r != nil {
			activity.logError(fmt.Sprintf("扫描课程异常 course=%+v", course), fmt.Errorf("%v\n%s", r, debug.Stack()))
			err = fmt.Errorf("扫描课程异常: %v", r)
		}
	}()
	return activity.scanCourse(ctx, session, course, seen, blocked)
}

func (activity *XXTActivity) runTaskUnit(ctx context.Context, worker *workerSession, unit taskUnit) (state taskUnitState, runErr error) {
	state = taskUnitCompleted
	activity.reportProgress(ProgressUpdate{
		CourseKey:      unit.Meta.CourseKey,
		CurrentCourse:  unit.Meta.CourseName,
		CurrentChapter: strings.TrimSpace(unit.Meta.KnowledgeLabel + " " + unit.Meta.KnowledgeName),
		CurrentKind:    unit.Meta.Kind,
		CurrentTitle:   unit.Meta.Title,
		Message:        "正在处理" + executionUnitLabel(unit.Meta.Kind),
	})
	defer func() {
		if r := recover(); r != nil {
			state = taskUnitRetryableFailed
			if err := ctx.Err(); err != nil {
				runErr = err
				return
			}
			activity.logError(activity.taskPrefix(unit.Meta)+" 执行异常", fmt.Errorf("%v\n%s", r, debug.Stack()))
			runErr = fmt.Errorf("%s执行异常: %v", executionUnitLabel(unit.Meta.Kind), r)
		}
	}()
	runCtx := aggregation.WithOCRErrorLogger(ctx, func(err error) {
		activity.logError(activity.taskPrefix(unit.Meta)+" OCR 完整诊断", err)
	})
	runCtx = aggregation.WithOCRResultLogger(runCtx, func(value string) {
		activity.log(activity.taskPrefix(unit.Meta) + " " + value)
	})
	if err := unit.Run(runCtx, worker); err != nil {
		if errors.Is(err, xuexitongApi.ErrRemoteWriteOutcomeUnknown) && unit.Meta.Kind != "课程作业" && unit.Meta.Kind != "考试" {
			activity.unconfirmedTaskPointWrite.Store(true)
		}
		activity.log(activity.taskPrefix(unit.Meta) + " 执行失败: " + err.Error())
		state = taskStateForError(err)
		runErr = err
	}
	return state, runErr
}

func dedupeBlockedNodes(nodes []blockedNode) []blockedNode {
	if len(nodes) == 0 {
		return nil
	}
	seen := make(map[int]int, len(nodes))
	result := make([]blockedNode, 0, len(nodes))
	for _, node := range nodes {
		if index, exists := seen[node.nodeID]; exists {
			if node.unavailablePoints > result[index].unavailablePoints {
				result[index].unavailablePoints = node.unavailablePoints
			}
			if result[index].label == "" {
				result[index].label = node.label
			}
			if result[index].name == "" {
				result[index].name = node.name
			}
			if result[index].status == "" {
				result[index].status = node.status
			}
			continue
		}
		seen[node.nodeID] = len(result)
		result = append(result, node)
	}
	return result
}
