package course

import (
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type Document struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Extension    string `json:"extension"`
	Size         int64  `json:"size,omitempty"`
	ChapterID    int    `json:"chapterId"`
	ChapterLabel string `json:"chapterLabel"`
	ChapterName  string `json:"chapterName"`
	ObjectID     string `json:"objectId,omitempty"`
}

type TaskPoint struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Module       string `json:"module"`
	Title        string `json:"title"`
	ChapterID    int    `json:"chapterId"`
	ChapterLabel string `json:"chapterLabel"`
	ChapterName  string `json:"chapterName"`
	CardIndex    int    `json:"cardIndex"`
	IframeIndex  int    `json:"iframeIndex"`
	IsTaskPoint  bool   `json:"isTaskPoint"`
	Completed    *bool  `json:"completed,omitempty"`
	Runnable     bool   `json:"runnable"`
}

type Detail struct {
	Scope                string                  `json:"-"`
	Course               aggregation.Course      `json:"course"`
	Processing           bool                    `json:"processing"`
	ProcessingTaskID     string                  `json:"processingTaskId,omitempty"`
	Chapters             aggregation.ChapterList `json:"chapters"`
	Works                []aggregation.Work      `json:"works"`
	Exams                []aggregation.Exam      `json:"exams"`
	Documents            []Document              `json:"documents"`
	TaskPoints           []TaskPoint             `json:"taskPoints"`
	TaskPointCount       int                     `json:"taskPointCount"`
	TaskPointsIncomplete bool                    `json:"taskPointsIncomplete"`
	Incomplete           bool                    `json:"incomplete"`
	PartialReasons       []string                `json:"partialReasons,omitempty"`
	BlockedChapterCount  int                     `json:"blockedChapterCount"`
	BlockedPointCount    int                     `json:"blockedPointCount"`
	HasReadTaskPoints    bool                    `json:"hasReadTaskPoints"`
	ReadTaskPointCount   int                     `json:"readTaskPointCount"`
	WorkSchedules        []TaskSchedule          `json:"-"`
	ExamSchedules        []TaskSchedule          `json:"-"`
}

type TaskSchedule struct {
	Status     string
	RemainTime string
	StartAt    *time.Time
	EndAt      *time.Time
}

type BlockedStats struct {
	ChapterCount int
	PointCount   int
}

type CatalogSourceStatus struct {
	Joined string `json:"joined"`
}

type CatalogResult struct {
	Courses      []aggregation.Course
	SourceStatus CatalogSourceStatus
}
