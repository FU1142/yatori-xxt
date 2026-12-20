package config

import "errors"

const (
	TaskKindTaskPoints = "task_points"
	TaskKindWorks      = "works"
	TaskKindExams      = "exams"

	DefaultWorkerCount = 3
)

type TaskTarget struct {
	ClassID string   `json:"classId" yaml:"classId"`
	ItemIDs []string `json:"itemIds" yaml:"itemIds"`
}

type CoursesSettings struct {
	ClassID      string   `json:"classId,omitempty" yaml:"classId,omitempty"`
	Name         string   `json:"name"`
	IncludeExams []string `json:"includeExams" yaml:"includeExams"`
	ExcludeExams []string `json:"excludeExams" yaml:"excludeExams"`
}

type CoursesCustom struct {
	DoChapterTest                       *bool             `json:"doChapterTest,omitempty" yaml:"doChapterTest,omitempty"`
	DoWork                              *bool             `json:"doWork,omitempty" yaml:"doWork,omitempty"`
	DoExam                              *bool             `json:"doExam,omitempty" yaml:"doExam,omitempty"`
	WorkAutoSubmit                      int               `json:"workAutoSubmit" yaml:"workAutoSubmit"`
	ExamAutoSubmit                      int               `json:"examAutoSubmit" yaml:"examAutoSubmit"`
	WorkAutoSubmitBeforeDeadlineMinutes int               `json:"workAutoSubmitBeforeDeadlineMinutes" yaml:"workAutoSubmitBeforeDeadlineMinutes"`
	ExcludeCourses                      []string          `json:"excludeCourses" yaml:"excludeCourses"`
	IncludeCourses                      []string          `json:"includeCourses" yaml:"includeCourses"`
	CoursesSettings                     []CoursesSettings `json:"coursesSettings" yaml:"coursesSettings"`
}

func (custom CoursesCustom) ValidateSubmitStrategies() error {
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

type User struct {
	AccountType   string        `json:"accountType" yaml:"accountType"`
	Account       string        `json:"account"`
	Password      string        `json:"password"`
	TaskKind      string        `json:"taskKind" yaml:"taskKind"`
	TaskTargets   []TaskTarget  `json:"taskTargets" yaml:"taskTargets"`
	WorkerCount   int           `json:"workerCount,omitempty" yaml:"workerCount,omitempty"`
	CoursesCustom CoursesCustom `json:"coursesCustom" yaml:"coursesCustom"`
	AccountID     string        `json:"-" yaml:"-"`
}

func (u User) EffectiveWorkerCount() int {
	if u.WorkerCount <= 0 {
		return DefaultWorkerCount
	}
	return u.WorkerCount
}
