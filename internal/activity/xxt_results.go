package activity

import (
	"context"
	"fmt"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func chapterCompleted(chapters *aggregation.ChapterList, chapterID int) bool {
	if chapters == nil || chapterID == 0 {
		return false
	}
	for _, chapter := range chapters.Knowledge {
		if chapter.ID == chapterID {
			return chapter.PointTotal > 0 && chapter.PointTotal == chapter.PointFinished
		}
	}
	return false
}

func (activity *XXTActivity) prepareListedUnit(course *aggregation.Course, unit taskUnit, status string, runnable bool) taskUnit {
	if previous, ok := activity.ResumeUnits[course.Key][unit.Key]; ok && previous.Status == "completed" || remoteTaskWriteStatusConfirmed(status) {
		unit.Run = func(context.Context, *workerSession) error { return nil }
	} else if !runnable {
		unit.Run = func(context.Context, *workerSession) error {
			return terminalTaskError(fmt.Errorf("%s不能执行且未确认完成，学习通状态: %s", unit.Meta.Title, status))
		}
	}
	return unit
}

func (activity *XXTActivity) markMissingListedTargets(course *aggregation.Course, seen map[string]struct{}, kind string, state runProgressState) runProgressState {
	for _, result := range activity.ResumeUnits[course.Key] {
		if result.Kind == kind {
			if _, present := seen[result.ItemID]; !present {
				seen[result.ItemID] = struct{}{}
				state.total++
				if result.Status == "completed" {
					state.completed++
				} else {
					state.unresolved++
					result.Status, result.Error = "unresolved", "此前未完成的目标未出现在学习通列表中，无法确认完成"
					activity.reportProgress(ProgressUpdate{CourseKey: course.Key, CurrentCourse: course.CourseName, UnitResult: &result})
				}
			}
		}
	}
	for _, target := range activity.User.TaskTargets {
		if strings.TrimSpace(target.ClassID) != strings.TrimSpace(course.Key) {
			continue
		}
		for _, itemID := range target.ItemIDs {
			itemID = strings.TrimSpace(itemID)
			if _, present := seen[itemID]; present {
				continue
			}
			seen[itemID] = struct{}{}
			state.total++
			state.unresolved++
			activity.reportProgress(ProgressUpdate{CourseKey: course.Key, CurrentCourse: course.CourseName,
				UnitResult: &UnitResult{Key: "target_missing:" + itemID, ItemID: itemID, Kind: kind, Title: itemID, Status: "unresolved", Error: "所选目标未出现在学习通列表中，无法确认完成"}})
		}
	}
	return state
}

func (activity *XXTActivity) reportCourseUnitProgress(course *aggregation.Course, kind string, title string, state runProgressState, message string) {
	activity.reportProgress(ProgressUpdate{
		CourseKey:       course.Key,
		TotalUnits:      state.total,
		CompletedUnits:  state.completed,
		FailedUnits:     state.failed,
		UnresolvedUnits: state.unresolved,
		CurrentCourse:   course.CourseName,
		ClearChapter:    true,
		CurrentKind:     kind,
		CurrentTitle:    title,
		Message:         message,
	})
}

func (activity *XXTActivity) runListedUnits(ctx context.Context, executor *taskExecutor, course *aggregation.Course, kind string, units []taskUnit, seen map[string]struct{}, state runProgressState) (runProgressState, error) {
	state = activity.markMissingListedTargets(course, seen, kind, state)
	state.total += len(units)
	result := activity.executeBatchSerialWithExecutor(ctx, executor, course, units, batchProgressState{courseKey: course.Key, courseName: course.CourseName, discoveredTotal: state.total, completedBefore: state.completed, failedBefore: state.failed, unresolvedBefore: state.unresolved})
	state.completed += len(result.completed)
	state.failed += len(result.failed) + len(result.terminalFailed)
	state.unresolved += len(result.unfinished)
	return state, result.err
}
