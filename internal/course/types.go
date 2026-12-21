package course

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type Detail struct {
	Course         aggregation.Course
	Chapters       aggregation.ChapterList
	Works          []aggregation.Work
	Exams          []aggregation.Exam
	Incomplete     bool
	PartialReasons []string
}

type CatalogResult struct {
	Courses []aggregation.Course
}
