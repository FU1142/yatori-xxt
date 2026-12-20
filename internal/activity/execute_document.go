package activity

import (
	"context"
	"errors"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) runDocumentTask(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, knowledge aggregation.KnowledgeItem, documentPoint xuexitongApi.DocumentPoint, classID int, courseID int) error {
	card, _, err := pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, documentPoint.KnowledgeID, documentPoint.CardIndex, course.Cpi)
	if err != nil {
		activity.log(activity.taskPrefix(meta) + " 任务点预检失败: " + err.Error())
		return err
	}
	refreshedPoint := documentPoint
	if _, err := refreshedPoint.AttachmentsDetection(card); err != nil {
		activity.log(activity.taskPrefix(meta) + " 文档任务点解析失败: " + err.Error())
		return err
	}
	if !refreshedPoint.IsJob {
		activity.log(activity.taskPrefix(meta) + " 该文档非任务点或已完成，已自动跳过")
		return nil
	}
	readResponseBody, execErr := executeDocumentAction(ctx, session.remoteSession, &refreshedPoint)
	readResponse, decodeErr := decodeTaskStatusResponse(readResponseBody)
	if decodeErr != nil || readResponse.Status == nil || execErr != nil || !*readResponse.Status {
		if execErr != nil {
			activity.log(activity.taskPrefix(meta) + " 文档学习提交失败: " + execErr.Error())
			return execErr
		}
		activity.log(activity.taskPrefix(meta) + " 文档学习提交异常: " + summarizeStatusResponse(readResponseBody, decodeErr, readResponse.Status))
		if decodeErr != nil {
			return decodeErr
		}
		return errors.New("文档学习提交失败")
	}
	activity.log(activity.taskPrefix(meta) + " 文档阅览状态: true")
	return nil
}
