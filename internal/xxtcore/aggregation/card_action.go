package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

type ChapterNotOpened struct{}

func (e ChapterNotOpened) Error() string {
	return "章节未开放"
}

type ChapterWorkQuestionError struct {
	Cause    error
	Response api.ChapterWorkQuestionResponse
}

func (e *ChapterWorkQuestionError) Error() string {
	if e == nil || e.Cause == nil {
		return "章节测试题目处理失败"
	}
	return e.Cause.Error()
}

func (e *ChapterWorkQuestionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

type APIError struct {
	Message string
	Body    string
}

func (e APIError) Error() string {
	if e.Body != "" {
		return e.Message + "; 响应: " + e.Body
	}
	return e.Message
}

func FetchChapterCardContext(ctx context.Context, cache *api.Session, classId, courseId, knowledgeId, cardIndex, cpi int) (interface{}, string, error) {
	cardHtml, err := cache.FetchChapterCardContext(ctx, classId, courseId, knowledgeId, cardIndex, cpi, 3, nil)
	if err != nil {
		var responseErr *api.CardResponseError
		if errors.As(err, &responseErr) && responseErr.Kind == "触发验证码" {
			utils.Print(utils.DEBUG, utils.RunFuncName(), "触发图片验证码，需要人工处理")
			if err := passImageCaptcha(ctx, cache); err != nil {
				return nil, "", fmt.Errorf("章节卡片验证码处理失败: %w", err)
			}
			cardHtml, err = cache.FetchChapterCardContext(ctx, classId, courseId, knowledgeId, cardIndex, cpi, 3, nil)
			utils.Print(utils.DEBUG, utils.RunFuncName(), "绕过成功")
		}
	}
	if err != nil && shouldRefreshChapterCardSession(err) {
		utils.Print(utils.DEBUG, utils.RunFuncName(), "章节卡片请求疑似会话失效，重登后重试一次")
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return nil, "", authErr
		}
		cardHtml, err = cache.FetchChapterCardContext(ctx, classId, courseId, knowledgeId, cardIndex, cpi, 3, nil)
	}
	if err != nil {
		return nil, "", fmt.Errorf("拉取章节卡片失败: %w", err)
	}

	if strings.Contains(cardHtml, `<p class="blankTips">章节未开放</p>`) {
		return nil, "", ChapterNotOpened{}
	}
	if faceRequired(cardHtml) {
		_, faceErr := VerifyFaceContext(ctx, cache, fmt.Sprintf("%d", courseId), fmt.Sprintf("%d", classId), fmt.Sprintf("%d", cpi), fmt.Sprintf("%d", knowledgeId))
		if faceErr != nil {
			return nil, "", faceErr
		}
		cardHtml, err = waitFaceCardPassed(ctx, func(ctx context.Context) (string, error) {
			return cache.FetchChapterCardContext(ctx, classId, courseId, knowledgeId, cardIndex, cpi, 3, nil)
		}, func(ctx context.Context) error {
			return passImageCaptcha(ctx, cache)
		}, waitCaptcha)
		if err != nil {
			return nil, "", fmt.Errorf("人脸识别后拉取章节卡片失败: %w", err)
		}
		if faceRequired(cardHtml) {
			return nil, "", errors.New("通过人脸识别失败: 人脸接口已返回通过，但章节仍然要求人脸识别(服务端状态未同步)")
		}

	}

	docQuery, err := goquery.NewDocumentFromReader(bytes.NewReader([]byte(cardHtml)))
	topInfo := docQuery.Find("div.tipInfo").Text()
	if strings.Contains(topInfo, "本课已开启学习进度控制") {
		re := regexp.MustCompile(`(\d+)/(\d+)`)
		matches := re.FindAllStringSubmatch(topInfo, -1)
		if len(matches) >= 2 {
			taskNum, _ := strconv.Atoi(matches[0][1])
			taskDenom, _ := strconv.Atoi(matches[0][2])
			timeNum, _ := strconv.Atoi(matches[1][1])
			timeDenom, _ := strconv.Atoi(matches[1][2])
			if taskNum == 0 || timeDenom-timeNum <= 0 {
				return nil, "", fmt.Errorf("本课已开启学习进度控制，今日还可完成%d/%d个视频任务点,已观看视频时长%d/%d分钟", taskNum, taskDenom, timeNum, timeDenom)
			}
		}
	}

	return parseAttachmentSetting(cardHtml)
}

func faceRequired(cardHtml string) bool {
	return strings.Contains(cardHtml, `title : "人脸识别"`)
}

func waitFaceCardPassed(ctx context.Context, fetch func(context.Context) (string, error), solveCaptcha func(context.Context) error, wait func(context.Context, time.Duration) error) (string, error) {
	const attempts = 4
	var cardHtml string
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if attempt > 0 {
			delay := 1500*time.Millisecond + time.Duration(rand.Int63n(int64(time.Second)+1))
			if err := wait(ctx, delay); err != nil {
				return "", err
			}
		}
		var err error
		cardHtml, err = fetch(ctx)
		if err != nil {
			var responseErr *api.CardResponseError
			if errors.As(err, &responseErr) && responseErr.Kind == "触发验证码" && attempt < attempts-1 {
				if err := solveCaptcha(ctx); err != nil {
					return "", err
				}
				continue
			}
			return "", err
		}
		if !faceRequired(cardHtml) {
			return cardHtml, nil
		}
	}
	return cardHtml, nil
}

func shouldRefreshChapterCardSession(err error) bool {
	var responseErr *api.CardResponseError
	if !errors.As(err, &responseErr) {
		return false
	}
	return responseErr.StatusCode == 400 || responseErr.StatusCode == 403 || responseErr.StatusCode >= 500 || responseErr.Kind == "学习通会话失效，返回登录页"
}

func parseAttachmentSetting(cardHtml string) (map[string]interface{}, string, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(cardHtml))
	if err != nil {
		return nil, "", fmt.Errorf("解析章节卡片 HTML 失败: %w; 响应: %s", err, cardHtml)
	}
	re := regexp.MustCompile(`(?:window\s*\.\s*AttachmentSetting|window\s*\[\s*["']AttachmentSetting["']\s*\])\s*=\s*`)
	match := re.FindStringIndex(cardHtml)
	if match != nil {
		var attachment map[string]interface{}
		if err := json.NewDecoder(strings.NewReader(cardHtml[match[1]:])).Decode(&attachment); err != nil {
			return nil, "", fmt.Errorf("解析 AttachmentSetting 失败: %w; 响应: %s", err, cardHtml)
		}
		if attachment == nil {
			return nil, "", APIError{Message: "AttachmentSetting 不是对象", Body: cardHtml}
		}
		value, _ := doc.Find("input#from").Attr("value")
		parts := strings.SplitN(value, "_", 4)
		enc := ""
		if len(parts) == 4 {
			enc = parts[3]
			attachment["enc"] = enc
		}
		return attachment, enc, nil
	}
	blankTips := strings.TrimSpace(doc.Find(".blankTips").Text())
	if strings.TrimRight(blankTips, "！!") == "章节未开放" {
		return nil, "", ChapterNotOpened{}
	}
	if blankTips == "" {
		blankTips = "章节卡片响应异常：缺少 AttachmentSetting"
	}
	return nil, "", APIError{Message: blankTips, Body: cardHtml}
}

func FetchVideoSessionContext(ctx context.Context, cache *api.Session, p *api.VideoPoint) (bool, error) {
	fetch, err := cache.FetchVideoSession(ctx, p, 3, nil)
	if err != nil {
		return false, err
	}
	return parseVideoMetadata(fetch, p)
}

func parseVideoMetadata(fetch string, p *api.VideoPoint) (bool, error) {
	var metadata struct {
		Status   string `json:"status"`
		DToken   string `json:"dtoken"`
		Duration int    `json:"duration"`
	}
	if err := json.Unmarshal([]byte(fetch), &metadata); err != nil {
		return false, fmt.Errorf("视频任务点响应格式异常: %w; 响应: %s", err, fetch)
	}
	if metadata.Status != "success" {
		return false, fmt.Errorf("视频任务点不可用，status=%q; 响应: %s", metadata.Status, fetch)
	}
	if metadata.DToken == "" || metadata.Duration <= 0 {
		return false, fmt.Errorf("视频元数据缺少有效 dtoken/duration; 响应: %s", fetch)
	}
	p.DToken, p.Duration = metadata.DToken, metadata.Duration
	return true, nil
}

func cleanText(text string) string {
	text = strings.TrimSpace(text)
	text = regexp.MustCompile(`\n+`).ReplaceAllString(text, " ")

	return regexp.MustCompile(`\s+`).ReplaceAllString(text, " ")
}

func FetchChapterWorkQuestionContext(ctx context.Context, cache *api.Session, workPoint *api.WorkPoint) (api.Question, error) {
	response, err := cache.FetchChapterWorkQuestionResponseContext(ctx, workPoint)
	if err != nil {
		return api.Question{}, &ChapterWorkQuestionError{Cause: fmt.Errorf("拉取章节测试题目失败: %w", err), Response: response}
	}
	question, err := ParseChapterWorkQuestion(response.Body)
	if err != nil {
		return api.Question{}, &ChapterWorkQuestionError{Cause: err, Response: response}
	}
	return question, nil
}

func isChapterWorkLockedPage(doc *goquery.Document) bool {
	locked := false
	doc.Find(".blankTips").EachWithBreak(func(_ int, selection *goquery.Selection) bool {
		text := cleanText(selection.Text())
		locked = strings.Contains(text, "章节未开放") || strings.Contains(text, "未解锁") ||
			strings.Contains(text, "前置任务未完成") || strings.Contains(text, "请先完成前置") ||
			strings.Contains(text, "请先完成上一章节")
		return !locked
	})
	return locked
}

func AIProblemMessage(paperTitle, typeStr string, topic api.ExamTurn) question.AIChatMessages {
	switch typeStr {
	case question.SingleChoice.String():
		return question.BuildAiQuestionMessage(topic.XueXChoiceQue.TurnStandardQuestion())
	case question.MultipleChoice.String():
		return question.BuildAiQuestionMessage(topic.XueXChoiceQue.TurnStandardQuestion())
	case question.TrueOrFalse.String():
		return question.BuildAiQuestionMessage(topic.XueXJudgeQue.TurnStandardQuestion())
	case question.FillInTheBlank.String():
		return question.BuildAiQuestionMessage(topic.XueXFillQue.TurnStandardQuestion())
	case question.ShortAnswer.String():
		return question.BuildAiQuestionMessage(topic.XueXShortQue.TurnStandardQuestion())
	case question.TermExplanation.String():
		return question.BuildAiQuestionMessage(topic.XueXTermExplanationQue.TurnStandardQuestion())
	case question.Essay.String():
		return question.BuildAiQuestionMessage(topic.XueXEssayQue.TurnStandardQuestion())
	case question.Matching.String():
		return question.BuildAiQuestionMessage(topic.XueXMatchingQue.TurnStandardQuestion())
	case question.QueOther.String():
		resQue := topic.XueXOtherQue.TurnStandardQuestion()
		resQue.Type = question.ShortAnswer.String()
		return question.BuildAiQuestionMessage(resQue)
	}

	return question.AIChatMessages{Messages: []question.Message{}}
}
