package config

import "errors"

const (
	TaskKindTaskPoints = "task_points"
	TaskKindWorks      = "works"
	TaskKindExams      = "exams"

	DefaultWorkerCount = 3
)

type TaskTarget struct {
	ClassID    string
	ItemIDs    []string
	ChapterIDs []int
}

type Batch struct {
	AccountID string
	Kind      string
	Courses   []string
	Target    *TaskTarget

	WorkAutoSubmit                      int
	ExamAutoSubmit                      int
	WorkAutoSubmitBeforeDeadlineMinutes int
}

func (custom *Batch) EnableDirectSubmission() {
	switch custom.Kind {
	case TaskKindWorks:
		custom.WorkAutoSubmit = 1
	case TaskKindExams:
		custom.ExamAutoSubmit = 1
	}
}

func (custom Batch) ValidateSubmitStrategies() error {
	if custom.WorkAutoSubmit != 0 && custom.WorkAutoSubmit != 1 {
		return errors.New("workAutoSubmit 必须是 0（仅保存）或 1（直接提交）")
	}
	if custom.ExamAutoSubmit != 0 && custom.ExamAutoSubmit != 1 {
		return errors.New("examAutoSubmit 必须是 0（仅保存）或 1（直接提交）")
	}
	if custom.WorkAutoSubmitBeforeDeadlineMinutes < 0 {
		return errors.New("workAutoSubmitBeforeDeadlineMinutes 不能为负数")
	}
	return nil
}

func (cfg AppConfig) ExecutionWorkers(kind string) int {
	if kind == TaskKindTaskPoints {
		return cfg.WorkerCount
	}
	return 1
}
