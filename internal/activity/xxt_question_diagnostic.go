package activity

import (
	"context"
	"errors"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type ChapterQuestionDiagnostic struct {
	TaskID        string                                   `json:"taskId"`
	CourseKey     string                                   `json:"courseKey,omitempty"`
	CourseName    string                                   `json:"courseName,omitempty"`
	ItemID        string                                   `json:"itemId,omitempty"`
	ItemTitle     string                                   `json:"itemTitle,omitempty"`
	KnowledgeID   int                                      `json:"knowledgeId,omitempty"`
	KnowledgeName string                                   `json:"knowledgeName,omitempty"`
	WorkID        string                                   `json:"workId,omitempty"`
	JobID         string                                   `json:"jobId,omitempty"`
	ClassID       string                                   `json:"classId,omitempty"`
	CourseID      string                                   `json:"courseId,omitempty"`
	CPI           string                                   `json:"cpi,omitempty"`
	Error         string                                   `json:"error"`
	Response      xuexitongApi.ChapterWorkQuestionResponse `json:"response"`
}

func (activity *XXTActivity) saveChapterQuestionDiagnostic(meta taskMeta, workPoint xuexitongApi.WorkPoint, err error) {
	if activity == nil || activity.questionDiagnosticf == nil || err == nil {
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "已截止，不能作答") {
		return
	}
	var chapterNotOpened aggregation.ChapterNotOpened
	if errors.As(err, &chapterNotOpened) {
		return
	}
	var questionErr *aggregation.ChapterWorkQuestionError
	if !errors.As(err, &questionErr) || strings.TrimSpace(questionErr.Response.Body) == "" {
		return
	}
	diagnostic := ChapterQuestionDiagnostic{
		CourseKey:     meta.CourseKey,
		CourseName:    meta.CourseName,
		ItemID:        meta.ItemID,
		ItemTitle:     meta.Title,
		KnowledgeID:   meta.KnowledgeID,
		KnowledgeName: meta.KnowledgeName,
		WorkID:        workPoint.WorkID,
		JobID:         workPoint.JobID,
		ClassID:       workPoint.ClassID,
		CourseID:      workPoint.CourseID,
		CPI:           workPoint.Cpi,
		Error:         err.Error(),
		Response:      questionErr.Response,
	}
	if saveErr := activity.questionDiagnosticf(diagnostic); saveErr != nil {
		activity.log(activity.taskPrefix(meta) + " 章节测试异常响应保存失败: " + saveErr.Error())
	}
}
