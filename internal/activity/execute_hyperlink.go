package activity

import (
	"context"
	"errors"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) runHyperlinkTask(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, knowledge aggregation.KnowledgeItem, hyperlinkPoint xuexitongApi.HyperlinkPoint, classID int, courseID int, prefetch taskPrefetch) error {
	card := prefetch.Card
	if card == nil {
		var err error
		card, _, err = pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, hyperlinkPoint.KnowledgeID, hyperlinkPoint.CardIndex, course.Cpi)
		if err != nil {
			activity.log(activity.taskPrefix(meta) + " 任务点预检失败: " + err.Error())
			return err
		}
	}
	openFromCard := func(card any) error {
		refreshedPoint := hyperlinkPoint
		refreshedPoint.AttachmentsDetection(card)
		visitResponseBody, execErr := aggregation.ExecuteHyperlink(session.remoteSession, &refreshedPoint)
		visitResponse, decodeErr := decodeTaskStatusResponse(visitResponseBody)
		if decodeErr != nil || visitResponse.Status == nil || execErr != nil || !*visitResponse.Status {
			if execErr != nil {
				activity.log(activity.taskPrefix(meta) + " 外链任务点学习提交失败: " + execErr.Error())
				return execErr
			} else {
				activity.log(activity.taskPrefix(meta) + " 外链任务点学习提交异常: " + summarizeStatusResponse(visitResponseBody, decodeErr, visitResponse.Status))
			}
			if decodeErr != nil {
				return decodeErr
			}
			return errors.New("外链任务点学习提交失败")
		}
		activity.log(activity.taskPrefix(meta) + " 外链任务点状态: true")
		return nil
	}
	err := openFromCard(card)
	if err == nil || prefetch.Card == nil {
		return err
	}
	activity.log(activity.taskPrefix(meta) + " 缓存任务点失效，重新拉取一次")
	card, _, refreshErr := pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, hyperlinkPoint.KnowledgeID, hyperlinkPoint.CardIndex, course.Cpi)
	if refreshErr != nil {
		activity.log(activity.taskPrefix(meta) + " 任务点刷新失败: " + refreshErr.Error())
		return err
	}
	return openFromCard(card)
}
