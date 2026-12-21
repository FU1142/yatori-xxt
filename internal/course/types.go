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

type Detail struct {
	Course         aggregation.Course
	Chapters       aggregation.ChapterList
	Works          []aggregation.Work
	Exams          []aggregation.Exam
	Documents      []Document
	Incomplete     bool
	PartialReasons []string
}

type CatalogResult struct {
	Courses []aggregation.Course
}
