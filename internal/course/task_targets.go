package course

import (
	"context"
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func ValidateTaskTarget(detail *Detail, kind string, target config.TaskTarget) error {
	available := make(map[string]bool)
	switch kind {
	case config.TaskKindTaskPoints:
		for _, point := range detail.TaskPoints {
			available[point.ID] = TaskPointRunnable(point)
		}
	case config.TaskKindWorks:
		for _, work := range detail.Works {
			available[WorkID(target.ClassID, work)] = WorkRunnable(work)
		}
	case config.TaskKindExams:
		for _, exam := range detail.Exams {
			available[ExamID(target.ClassID, exam)] = ExamRunnable(exam)
		}
	}
	for _, itemID := range target.ItemIDs {
		runnable, exists := available[itemID]
		if !exists {
			if kind == config.TaskKindTaskPoints && detail.TaskPointsIncomplete {
				return fmt.Errorf("课程 %s 的任务项目列表不完整，请稍后重试", target.ClassID)
			}
			return fmt.Errorf("任务项目不存在或已失效: %s", itemID)
		}
		if !runnable {
			return fmt.Errorf("任务项目当前不可执行: %s", itemID)
		}
	}
	return nil
}

func ValidateTaskTargetsWithSession(ctx context.Context, sessions xxt.Acquirer, user config.User) error {
	catalog, err := PullCoursesWithSessionContext(ctx, sessions, user)
	if err != nil {
		return err
	}
	byClass := make(map[string]aggregation.Course, len(catalog))
	for _, selected := range catalog {
		byClass[selected.Key] = selected
	}
	for _, target := range user.TaskTargets {
		selected, ok := byClass[target.ClassID]
		if !ok {
			return fmt.Errorf("课程不存在: %s", target.ClassID)
		}
		if err := runWithTimeout(ctx, defaultRemoteCallTimeout, func(callCtx context.Context) error {
			detail := &Detail{}
			var err error
			switch user.TaskKind {
			case config.TaskKindTaskPoints:
				detail, err = PullDetailForCourseWithSessionContext(callCtx, sessions, user, selected)
			case config.TaskKindWorks:
				detail.Works, err = PullWorksForCourseWithSessionContext(callCtx, sessions, user, selected)
			case config.TaskKindExams:
				detail.Exams, err = PullExamsForCourseWithSessionContext(callCtx, sessions, user, selected)
			}
			if err != nil {
				return err
			}
			return ValidateTaskTarget(detail, user.TaskKind, target)
		}); err != nil {
			return err
		}
	}
	return nil
}
