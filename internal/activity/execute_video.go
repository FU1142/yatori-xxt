package activity

import (
	"context"
	"errors"
	"fmt"
	coursepkg "github.com/yatori-dev/yatori-xxt/internal/course"
	"net"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var errVideoUnconfirmed = errors.New("视频已播放至末尾，但远端尚未确认完成")

var errVideoOutTime = errors.New("观看时长超过阈值")

func (activity *XXTActivity) runMediaTask(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, knowledge aggregation.KnowledgeItem, mediaPoint xuexitongApi.VideoPoint, classID int, prefetch taskPrefetch) error {
	courseID := coursepkg.AtoiOrZero(course.CourseID)
	card := prefetch.Card
	enc := prefetch.Enc
	if card == nil {
		var err error
		card, enc, err = pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, mediaPoint.KnowledgeID, mediaPoint.CardIndex, course.Cpi)
		if err != nil {
			activity.log(activity.taskPrefix(meta) + " 任务点预检失败: " + err.Error())
			return err
		}
	}
	runFromCard := func(card any, enc string) error {
		refreshedPoint := mediaPoint
		refreshedPoint.Attachment = nil
		if _, err := refreshedPoint.AttachmentsDetection(card); err != nil {
			return err
		}
		if refreshedPoint.Attachment == nil && refreshedPoint.JobID != "" {
			return unfinishedTaskError(errors.New("刷新卡片未找到对应视频，无法确认完成"))
		}
		if refreshedPoint.IsPassed || !refreshedPoint.IsJob || (refreshedPoint.Duration <= refreshedPoint.PlayTime && refreshedPoint.JobID == "" && refreshedPoint.Attachment == nil) {
			activity.log(activity.taskPrefix(meta) + " 该视频非任务点或已完成，已自动跳过")
			return nil
		}
		refreshedPoint.Enc = enc
		if attachment, ok := refreshedPoint.Attachment.(map[string]interface{}); ok {
			if played, ok := attachment["playTime"].(float64); ok {
				refreshedPoint.PlayTime = max(refreshedPoint.PlayTime, int(played)/1000)
			}
		}
		runErr := activity.executeMedia(ctx, session, meta, course, knowledge, &refreshedPoint)
		mediaPoint.PlayTime = max(mediaPoint.PlayTime, refreshedPoint.PlayTime)
		return runErr
	}
	err := runFromCard(card, enc)
	if errors.Is(err, errVideoOutTime) || errors.Is(err, errVideoUnconfirmed) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		activity.log(activity.taskPrefix(meta) + " 视频完成状态未确认，重新拉取任务点状态及播放参数")
		card, enc, refreshErr := pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, mediaPoint.KnowledgeID, mediaPoint.CardIndex, course.Cpi)
		if refreshErr != nil {
			activity.log(activity.taskPrefix(meta) + " 任务点状态刷新失败: " + refreshErr.Error())
			return err
		}
		if errors.Is(err, errVideoUnconfirmed) {
			refreshedPoint := mediaPoint
			if _, detectionErr := refreshedPoint.AttachmentsDetection(card); detectionErr == nil && refreshedPoint.IsPassed {
				activity.log(activity.taskPrefix(meta) + " 任务点刷新确认视频已完成")
				return nil
			}
			return err
		}
		return runFromCard(card, enc)
	}
	if err == nil || prefetch.Card == nil || taskStateForError(err) != taskUnitRetryableFailed {
		return err
	}
	activity.log(activity.taskPrefix(meta) + " 缓存任务点失效，重新拉取一次")
	card, enc, refreshErr := pageMobileChapterCardAction(ctx, session.remoteSession, classID, courseID, mediaPoint.KnowledgeID, mediaPoint.CardIndex, course.Cpi)
	if refreshErr != nil {
		activity.log(activity.taskPrefix(meta) + " 任务点刷新失败: " + refreshErr.Error())
		return err
	}
	return runFromCard(card, enc)
}

func (activity *XXTActivity) executeMedia(ctx context.Context, session *workerSession, meta taskMeta, course aggregation.Course, knowledge aggregation.KnowledgeItem, mediaPoint *xuexitongApi.VideoPoint) error {
	mediaName := mediaTaskKind(*mediaPoint)
	if loaded, err := fetchMediaSessionFn(ctx, session.remoteSession, mediaPoint); !loaded {
		activity.log(activity.taskPrefix(meta) + " " + mediaName + "任务点解析失败: " + fmt.Sprint(err))
		if err == nil {
			err = errors.New(mediaName + "任务点解析失败")
		}
		return terminalTaskError(err)
	}

	playedSeconds := min(max(mediaPoint.PlayTime, 0), mediaPoint.Duration)
	defer func() { mediaPoint.PlayTime = max(mediaPoint.PlayTime, playedSeconds) }()
	reportIntervalSeconds := 58
	mode := 1
	riskRetries := 0
	outTimeRetries := 0
	finishRetries := 0
	transientRetries := 0
	notFoundFailures := 0
	faceAttempted := false

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var progressResponseBody string
		var err error
		if playedSeconds != mediaPoint.Duration {
			if playedSeconds == mediaPoint.PlayTime {
				progressResponseBody, err = submitStudyTimeFn(ctx, session.remoteSession, mediaPoint, playedSeconds, mode, 3)
			} else {
				progressResponseBody, err = submitStudyTimeFn(ctx, session.remoteSession, mediaPoint, playedSeconds, mode, 0)
			}
		} else {
			progressResponseBody, err = submitStudyTimeFn(ctx, session.remoteSession, mediaPoint, playedSeconds, mode, 0)
		}

		if err != nil {
			switch {
			case strings.Contains(err.Error(), "failed to fetch video, status code: 500"):
				activity.log(activity.taskPrefix(meta) + " 提交学时接口访问异常: " + err.Error())
				riskRetries++
				if riskRetries > 8 {
					return unfinishedTaskError(err)
				}
				if playedSeconds < mediaPoint.Duration {
					playedSeconds = min(mediaPoint.Duration, playedSeconds+reportIntervalSeconds)
				}
				if !sleepContextForVideo(ctx, time.Second) {
					return ctx.Err()
				}
				continue
			case strings.Contains(err.Error(), "failed to fetch video, status code: 403"):
				if mode == 1 {
					mode = 0
					activity.log(activity.taskPrefix(meta) + " 检测到手机端触发403，正在切换为Web端")
					continue
				}
				if faceAttempted {
					return terminalTaskError(err)
				}
				faceAttempted = true
				_, _, _, successEnc, passErr := passFacePCAction(ctx, session.remoteSession, mediaPoint.CourseID, mediaPoint.ClassID, mediaPoint.Cpi, fmt.Sprintf("%d", mediaPoint.KnowledgeID), mediaPoint.Enc, mediaPoint.JobID, mediaPoint.ObjectID, mediaPoint.Mid, mediaPoint.RandomCaptureTime)
				if passErr != nil {
					activity.log(activity.taskPrefix(meta) + " 档案人脸校验失败: " + passErr.Error())
					return terminalTaskError(passErr)
				} else {
					mediaPoint.VideoFaceCaptureEnc = successEnc
					activity.log(activity.taskPrefix(meta) + " 档案人脸校验通过")
				}
				if !sleepContextForVideo(ctx, 5*time.Second) {
					return ctx.Err()
				}
				continue
			case strings.Contains(err.Error(), "failed to fetch video, status code: 404"):
				notFoundFailures++
				if notFoundFailures >= 3 {
					return terminalTaskError(err)
				}
				if !sleepContextForVideo(ctx, 10*time.Second) {
					return ctx.Err()
				}
				continue
			default:
				if ctx.Err() != nil {
					return ctx.Err()
				}
				transientRetries++
				if transientRetries > 8 {
					return unfinishedTaskError(err)
				}
				if isTransientMediaError(err) {
					activity.log(activity.taskPrefix(meta) + " 提交学时暂时失败，继续推进播放: " + summarizeRemoteResponse(progressResponseBody, err))
				} else {
					activity.log(activity.taskPrefix(meta) + " 提交学时接口访问异常，继续推进播放: " + summarizeRemoteResponse(progressResponseBody, err))
				}
				if playedSeconds < mediaPoint.Duration {
					playedSeconds = min(mediaPoint.Duration, playedSeconds+reportIntervalSeconds)
				}
				if !sleepContextForVideo(ctx, time.Second) {
					return ctx.Err()
				}
				continue
			}
		}

		progressResponse, decodeErr := decodeMediaProgressResponse(progressResponseBody)
		if decodeErr != nil || progressResponse.IsPassed == nil {
			activity.log(activity.taskPrefix(meta) + " 提交学时接口访问异常: " + summarizeRemoteResponse(progressResponseBody, decodeErr))
			if decodeErr != nil {
				if strings.HasPrefix(strings.TrimSpace(progressResponseBody), "<") && transientRetries < 1 {
					transientRetries++
					if !sleepContextForVideo(ctx, 5*time.Second) {
						return ctx.Err()
					}
					continue
				}
				return terminalTaskError(fmt.Errorf("视频学时响应解析失败: %w; body=%s", decodeErr, progressResponseBody))
			}
			return terminalTaskError(errors.New("提交学时响应缺少 isPassed"))
		}
		if *progressResponse.IsPassed {
			activity.log(activity.taskPrefix(meta) + " 提交成功，任务点已完成")
			return nil
		}
		if progressResponse.OutTimeMsg == "观看时长超过阈值" {
			activity.log(activity.taskPrefix(meta) + " 观看时长超过阈值，已直接提交")
			if outTimeRetries >= 1 {
				return unfinishedTaskError(fmt.Errorf("过超提交失败: %w", errVideoOutTime))
			}
			outTimeRetries++
			if !sleepContextForVideo(ctx, 15*time.Second) {
				return ctx.Err()
			}
			continue
		}
		if mediaPoint.Duration-playedSeconds < reportIntervalSeconds && mediaPoint.Duration != playedSeconds {
			remaining := mediaPoint.Duration - playedSeconds
			playedSeconds = mediaPoint.Duration
			if !sleepContextForVideo(ctx, time.Duration(max(remaining, 0))*time.Second) {
				return ctx.Err()
			}
			continue
		}
		if mediaPoint.Duration == playedSeconds {
			if mediaPoint.JobID == "" && mediaPoint.Attachment == nil {
				activity.log(activity.taskPrefix(meta) + " 该" + mediaName + "为非任务点，看完后直接跳入下一任务点")
				return nil
			}
			if finishRetries >= 10 {
				activity.log(activity.taskPrefix(meta) + " 视频末尾提交已用尽，任务点未确认完成")
				return unfinishedTaskError(errVideoUnconfirmed)
			}
			finishRetries++
			if !sleepContextForVideo(ctx, 5*time.Second) {
				return ctx.Err()
			}
			continue
		}
		progress := float32(playedSeconds) / float32(max(mediaPoint.Duration, 1)) * 100
		activity.log(activity.taskPrefix(meta) + fmt.Sprintf(" 提交状态 %t，观看时间 %d/%d，观看进度 %.2f%%", *progressResponse.IsPassed, playedSeconds, mediaPoint.Duration, progress))
		playedSeconds += reportIntervalSeconds
		if !sleepContextForVideo(ctx, time.Duration(reportIntervalSeconds)*time.Second) {
			return ctx.Err()
		}
	}
}

func defaultSubmitStudyTime(ctx context.Context, remoteSession *xuexitongApi.Session, mediaPoint *xuexitongApi.VideoPoint, playedSeconds int, mode int, submitType int) (string, error) {
	if mediaPoint.Type == xuexitongApi.InsertAudio {
		return aggregation.SubmitAudioProgressContext(ctx, remoteSession, mediaPoint, playedSeconds, mode, submitType)
	}
	return aggregation.SubmitVideoProgressContext(ctx, remoteSession, mediaPoint, playedSeconds, mode, submitType)
}

func isTransientMediaError(err error) bool {
	var networkError net.Error
	if errors.As(err, &networkError) {
		return true
	}
	var remoteError *xuexitongApi.RemoteError
	return errors.As(err, &remoteError) && (remoteError.StatusCode >= 500 || remoteError.StatusCode == 408 || remoteError.StatusCode == 429)
}
