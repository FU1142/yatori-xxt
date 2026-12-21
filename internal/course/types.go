package course

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type Document struct {
	Name         string
	Type         string
	Extension    string
	Size         int64
	ChapterID    int
	ChapterLabel string
	ChapterName  string
	ObjectID     string
}

type TaskPoint struct {
	ID           string
	Kind         string
	Module       string
	Title        string
	ChapterID    int
	ChapterLabel string
	ChapterName  string
	CardIndex    int
	IframeIndex  int
	IsTaskPoint  bool
	Completed    *bool
}

type Detail struct {
	Course     aggregation.Course
	Chapters   aggregation.ChapterList
	Works      []aggregation.Work
	Exams      []aggregation.Exam
	Documents  []Document
	TaskPoints []TaskPoint

	TaskPointsIncomplete bool
	Incomplete           bool
	PartialReasons       []string
}

type CatalogResult struct {
	Courses []aggregation.Course
}
