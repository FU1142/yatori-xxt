package course

import (
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/config"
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
