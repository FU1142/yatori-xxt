package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/thedevsaddam/gojsonq"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"golang.org/x/net/html"
)

var reWhitespace = regexp.MustCompile(`\s+`)

type Card struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	CardOrder   int    `json:"cardorder"`
	KnowledgeID int    `json:"knowledgeid"`
}

type DataItem struct {
	ClickCount     int    `json:"clickcount"`
	Createtime     int64  `json:"createtime"`
	OpenLock       int    `json:"openlock"`
	IndexOrder     int    `json:"indexorder"`
	Name           string `json:"name"`
	LastModifyTime int64  `json:"lastmodifytime"`
	ID             int    `json:"id"`
	Label          string `json:"label"`
	Layer          int    `json:"layer"`
	Card           struct {
		Data []Card `json:"data"`
	} `json:"card"`
	ParentNodeID int    `json:"parentnodeid"`
	Status       string `json:"status"`
}

type APIResponse struct {
	Data []DataItem `json:"data"`
}

func isReauthStatus(err error) bool {
	return IsHTTPStatus(err, 500) || IsHTTPStatus(err, 202) || IsHTTPStatus(err, 400) || IsHTTPStatus(err, 403)
}

func extractMapJobID(m map[string]interface{}) string {
	var out string
	for _, k := range []string{"jobid", "_jobid"} {
		switch v := m[k].(type) {
		case string:
			out = v
		case float64:
			out = strconv.Itoa(int(v))
		}
	}
	return out
}

func uidFromCookies(cache *api.Session) string {
	for _, c := range cache.GetCookies() {
		if c.Name == "_uid" {
			return c.Value
		}
	}
	return ""
}

func FetchChapterPointsContext(ctx context.Context, cache *api.Session, chapters *ChapterList, nodes []int, index, courseId, classId, cpi int) ([]Card, []api.Point, error) {
	cords, err := cache.FetchChapterCardDataContext(ctx, nodes, index, courseId, 5, nil)
	if err != nil {
		if isReauthStatus(err) {
			if authErr := Reauthenticate(ctx, cache); authErr != nil {
				return nil, nil, authErr
			}
			cords, err = cache.FetchChapterCardDataContext(ctx, nodes, index, courseId, 5, nil)
		} else if errors.Is(err, api.ErrImageCaptchaRequired) {
			if capErr := passImageCaptcha(ctx, cache); capErr != nil {
				return nil, nil, fmt.Errorf("章节卡片验证码处理失败: %w", capErr)
			}
			cords, err = cache.FetchChapterCardDataContext(ctx, nodes, index, courseId, 5, nil)
		}
	}
	if err != nil {
		return []Card{}, nil, err
	}
	var apiResp APIResponse
	if err := json.NewDecoder(bytes.NewBufferString(cords)).Decode(&apiResp); err != nil {
		return []Card{}, nil, err
	}
	if len(apiResp.Data) == 0 {
		return []Card{}, nil, errors.New("解析章节任务点响应失败: data 为空")
	}

	cards := apiResp.Data[0].Card.Data
	courseIDStr, classIDStr, cpiStr := strconv.Itoa(courseId), strconv.Itoa(classId), strconv.Itoa(cpi)
	pointObjs := make([]api.Point, 0)
	for cardIndex, card := range cards {
		if card.Description == "" {
			continue
		}
		points, err := parseIframeData(card.Description)
		if err != nil {
			continue
		}
		for _, point := range points {
			pointType, ok := point.Other["module"]
			if !ok || !point.HasData {
				continue
			}
			var pointObj api.Point
			switch pointType {
			case string(api.Video), string(api.InsertAudio):
				objectID, okID := point.Data["objectid"].(string)
				if !okID || objectID == "" {
					continue
				}
				vp := api.VideoPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr,
					KnowledgeID: card.KnowledgeID, Cpi: cpiStr, ObjectID: objectID,
					Type: api.CardType(pointType), IsSet: true, JobID: extractMapJobID(point.Data),
				}
				if name, ok := point.Data["name"].(string); ok {
					vp.Title, _ = url.QueryUnescape(name)
				}
				cords2, _ := cache.FetchChapterCardMetadataContext(ctx, classIDStr, courseIDStr, strconv.Itoa(card.KnowledgeID), cpiStr, 3, nil)
				if list, ok := gojsonq.New().JSONString(cords2).Find("attachments").([]interface{}); ok {
					for _, raw := range list {
						obj, ok := raw.(map[string]interface{})
						if !ok || vp.JobID != extractMapJobID(obj) {
							continue
						}
						if s, ok := obj["otherInfo"].(string); ok && len(s) > 80 {
							vp.OtherInfo = s
							if jid, ok := obj["jobid"].(string); ok {
								vp.JobID = jid
							}
						}
						if pt, ok := obj["playTime"].(float64); ok {
							vp.PlayTime = int(pt) / 1000
						}
					}
				}
				pointObj.VideoPoint = vp
			case string(api.Work):
				workID, _ := point.Data["workid"].(string)
				if workID == "" {
					if v, ok := point.Data["workid"].(float64); ok {
						workID = strconv.Itoa(int(v))
					}
				}
				schoolID, _ := point.Data["schoolid"].(string)
				if schoolID == "" {
					schoolID = "0"
				}
				jobID, _ := point.Data["_jobid"].(string)
				if workID == "" || jobID == "" {
					continue
				}
				pointObj.WorkPoint = api.WorkPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, WorkID: workID, SchoolID: schoolID, JobID: jobID, Type: api.Work, IsSet: true,
				}
			case string(api.Insertdoc), string(api.Document):
				objectID, _ := point.Data["objectid"].(string)
				jobID, _ := point.Data["_jobid"].(string)
				if objectID == "" || jobID == "" {
					continue
				}
				pointObj.DocumentPoint = api.DocumentPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, ObjectID: objectID, JobID: jobID, Type: api.Document, IsSet: true,
				}
			case string(api.InsertReadV2), string(api.InsertBook):
				jobID, _ := point.Data["_jobid"].(string)
				if jobID == "" {
					continue
				}
				dp := api.DocumentPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, JobID: jobID, Type: api.CardType(pointType), IsSet: true,
				}
				if pointType == string(api.InsertReadV2) {
					dp.Title, _ = point.Data["title"].(string)
					dp.Read, _ = point.Data["resd"].(bool)
				}
				pointObj.DocumentPoint = dp
			case string(api.Hyperlink):
				jobID, _ := point.Data["_jobid"].(string)
				if jobID == "" {
					continue
				}
				linkType, _ := point.Data["linkType"].(float64)
				pointObj.HyperlinkPoint = api.HyperlinkPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, JobID: jobID, LinkType: int(linkType), Type: api.Hyperlink, IsSet: true,
				}
			case string(api.Insertlive):
				jobID, _ := point.Data["_jobid"].(string)
				if jobID == "" {
					continue
				}
				lp := api.LivePoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, JobID: jobID, Type: api.Insertlive, IsSet: true, Module: point.Other["module"],
					UserId: uidFromCookies(cache),
				}
				lp.Title, _ = point.Data["title"].(string)
				lp.LiveStatusStr, _ = point.Data["liveStatus"].(string)
				lp.StreamName, _ = point.Data["streamName"].(string)
				if lid, ok := point.Data["liveId"].(float64); ok {
					lp.LiveId = strconv.FormatInt(int64(lid), 10)
				}
				lp.Live, _ = point.Data["live"].(bool)
				lp.Vdoid, _ = point.Data["vdoid"].(string)
				pointObj.LivePoint = lp
			case string(api.Insertbbs):
				jobID, _ := point.Data["_jobid"].(string)
				if jobID == "" {
					continue
				}
				bp := api.BBSPoint{
					CardIndex: cardIndex, CourseID: courseIDStr, ClassID: classIDStr, KnowledgeID: card.KnowledgeID,
					Cpi: cpiStr, JobID: jobID, Type: api.Insertbbs, IsSet: true, Module: point.Other["module"],
				}
				bp.Title, _ = point.Data["title"].(string)
				bp.Detail, _ = point.Data["detail"].(string)
				bp.Mid, _ = point.Data["mid"].(string)
				if avr, ok := point.Data["allowViewReply"].(float64); ok {
					bp.AllowViewReply = int(avr)
				}
				bp.ReplyTimes, _ = point.Data["replytimes"].(string)
				bp.ReplayWordNum, _ = point.Data["replywordnum"].(string)
				bp.EndTime, _ = point.Data["endtime"].(string)
				bp.IsJob, _ = point.Data["isJob"].(bool)
				pointObj.LivePoint.UserId = uidFromCookies(cache)
				pointObj.BBSPoint = bp
			default:
				utils.Print(utils.INFO, "未知的任务点类型: ", pointType, fmt.Sprintf("%+v", point))
				continue
			}
			pointObjs = append(pointObjs, pointObj)
		}
	}
	return cards, pointObjs, nil
}

func OpenChapterContext(ctx context.Context, cache *api.Session, courseId, clazzid, chapterId, cpi string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	err := cache.OpenChapterRequestContext(ctx, courseId, clazzid, chapterId, cpi, 3, nil)
	if err != nil && IsHTTPStatus(err, 500) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return authErr
		}
		err = cache.OpenChapterRequestContext(ctx, courseId, clazzid, chapterId, cpi, 3, nil)
	}
	if err != nil {
		if isReauthStatus(err) {
			if authErr := Reauthenticate(ctx, cache); authErr != nil {
				return authErr
			}
			err = cache.OpenChapterRequestContext(ctx, courseId, clazzid, chapterId, cpi, 3, nil)
		} else if errors.Is(err, api.ErrImageCaptchaRequired) {
			if capErr := SolveImageCaptchaContext(ctx, cache); capErr != nil {
				return fmt.Errorf("进入章节验证码处理失败: %w", capErr)
			}
			err = cache.OpenChapterRequestContext(ctx, courseId, clazzid, chapterId, cpi, 3, nil)
		}
	}
	return err
}

type IframeAttributes struct {
	Data    map[string]interface{} `json:"data"`
	Other   map[string]string
	HasData bool
}

func parseIframeData(htmlString string) ([]IframeAttributes, error) {
	node, err := html.Parse(strings.NewReader(htmlString))
	if err != nil {
		return nil, err
	}
	var iframes []IframeAttributes
	var traverse func(*html.Node)
	traverse = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "iframe" {
			attrs := IframeAttributes{Other: make(map[string]string)}
			for _, attr := range n.Attr {
				if attr.Key == "data" && strings.TrimSpace(attr.Val) != "" {
					attrs.HasData = true
					cleaned := reWhitespace.ReplaceAllString(strings.ReplaceAll(attr.Val, "&quot;", `"`), "")
					_ = json.Unmarshal([]byte(cleaned), &attrs.Data)
				} else {
					attrs.Other[attr.Key] = attr.Val
				}
			}
			iframes = append(iframes, attrs)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			traverse(c)
		}
	}
	traverse(node)
	return iframes, nil
}
