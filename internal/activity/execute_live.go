package activity

import (
	"context"
	"fmt"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func (activity *XXTActivity) runLiveTask(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, knowledge aggregation.KnowledgeItem, livePoint xuexitongApi.LivePoint, classID int, courseID int, prefetch taskPrefetch) error {
	card := prefetch.Card
	if card == nil {
		var err error
		card, _, err = pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, livePoint.KnowledgeID, livePoint.CardIndex, course.Cpi)
		if err != nil {
			activity.log(activity.taskPrefix(meta) + " 任务点预检失败: " + err.Error())
			return err
		}
	}
	runFromCard := func(card any) error {
		refreshedPoint := livePoint
		refreshedPoint.AttachmentsDetection(card)
		if !refreshedPoint.IsJob {
			activity.log(activity.taskPrefix(meta) + " 该直播非任务点或已完成，已自动跳过")
			return nil
		}

		if err := aggregation.PullLiveInfoContext(ctx, session.remoteSession, &refreshedPoint); err != nil {
			return err
		}
		if refreshedPoint.LiveStatusCode == 0 {
			activity.log(activity.taskPrefix(meta) + " 该直播任务点还未开播，已自动跳过")
			return nil
		}
		relationResponseBody, relationErr := aggregation.LiveCreateRelationContext(ctx, session.remoteSession, &refreshedPoint)
		if relationErr != nil {
			activity.log(activity.taskPrefix(meta) + " 直播任务点建立联系失败: " + summarizeRemoteResponse(relationResponseBody, relationErr))
		} else {
			activity.log(activity.taskPrefix(meta) + " 直播任务点建立联系成功: " + summarizeRemoteResponse(relationResponseBody, nil))
		}

		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			progressResponseBody, execErr := aggregation.ExecuteLiveContext(ctx, session.remoteSession, &refreshedPoint)
			if err := aggregation.PullLiveInfoContext(ctx, session.remoteSession, &refreshedPoint); err != nil {
				return err
			}
			if execErr != nil {
				activity.log(activity.taskPrefix(meta) + " 直播任务点学习提交失败: " + summarizeRemoteResponse(progressResponseBody, execErr))
				return execErr
			} else {
				activity.log(activity.taskPrefix(meta) + fmt.Sprintf(" 直播任务点状态: %s，观看进度 %.2f%%", summarizeRemoteResponse(progressResponseBody, nil), refreshedPoint.VideoCompletePercent))
			}
			if refreshedPoint.VideoCompletePercent >= 90 {
				activity.log(activity.taskPrefix(meta) + " 直播任务点已完成")
				return nil
			}
			if !sleepContext(ctx, 30*time.Second) {
				return ctx.Err()
			}
		}
	}
	err := runFromCard(card)
	if err == nil || prefetch.Card == nil {
		return err
	}
	activity.log(activity.taskPrefix(meta) + " 缓存任务点失效，重新拉取一次")
	card, _, refreshErr := pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, livePoint.KnowledgeID, livePoint.CardIndex, course.Cpi)
	if refreshErr != nil {
		activity.log(activity.taskPrefix(meta) + " 任务点刷新失败: " + refreshErr.Error())
		return err
	}
	return runFromCard(card)
}
