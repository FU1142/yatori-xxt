package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

type Course struct {
	Cpi            int     `json:"cpi"`
	Key            string  `json:"key"`
	CourseID       string  `json:"courseId"`
	ChatID         string  `json:"chatId"`
	CourseTeacher  string  `json:"courseTeacher"`
	CourseName     string  `json:"courseName"`
	CourseImage    string  `json:"courseImage"`
	CourseDataID   int     `json:"courseDataId"`
	ContentID      int     `json:"ContentID"`
	IsStart        bool    `json:"isstart"`
	State          int     `json:"state"`
	BeginDate      string  `json:"beginDate,omitempty"`
	EndDate        string  `json:"endDate,omitempty"`
	JobFinishCount int     `json:"jobFinishCount"`
	JobCount       int     `json:"jobCount"`
	JobRate        float64 `json:"jobRate"`
}

type ChapterList struct {
	ChatID    string          `json:"chatid"`
	IsStart   bool            `json:"isstart"`
	Bbsid     string          `json:"bbsid"`
	Knowledge []KnowledgeItem `json:"knowledge"`
}

type jsonText string

func (v *jsonText) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) || len(data) == 0 {
		*v = ""
		return nil
	}
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*v = jsonText(value)
		return nil
	}
	if _, err := strconv.ParseFloat(string(data), 64); err != nil {
		return fmt.Errorf("expected string or number, got %s", data)
	}
	*v = jsonText(data)
	return nil
}

type KnowledgeItem struct {
	JobCount      int           `json:"jobcount"`
	IsReview      int           `json:"isreview"`
	Attachment    []interface{} `json:"attachment"`
	IndexOrder    int           `json:"indexorder"`
	Name          string        `json:"name"`
	ID            int           `json:"id"`
	Label         string        `json:"label"`
	Layer         int           `json:"layer"`
	ParentNodeID  int           `json:"parentnodeid"`
	Status        string        `json:"status"`
	BeginTime     string        `json:"begintime,omitempty"`
	EndTime       string        `json:"endtime,omitempty"`
	OpenLock      int           `json:"openlock,omitempty"`
	PointTotal    int           `json:"pointTotal,omitempty"`
	PointFinished int           `json:"pointFinished,omitempty"`
}

func FetchCourseOutlineContext(ctx context.Context, cache *api.Session, cpi, key int) (chaptersList ChapterList, ok bool, err error) {
	chapter, err := cache.FetchChapterContext(ctx, cpi, key, 3, nil)
	if err != nil && isHTTP403(err) {
		utils.Print(utils.DEBUG, "课程章节请求返回403，重登后重试一次")
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return ChapterList{}, false, authErr
		}
		chapter, err = cache.FetchChapterContext(ctx, cpi, key, 3, nil)
	}
	if err != nil {
		return ChapterList{}, false, errors.New("[" + cache.Name + "] " + " 拉取章节失败" + err.Error())
	}

	type chapterKnowledge struct {
		JobCount   int      `json:"jobcount"`
		IsReview   int      `json:"isreview"`
		IndexOrder int      `json:"indexorder"`
		Name       string   `json:"name"`
		ID         int      `json:"id"`
		Label      string   `json:"label"`
		Layer      int      `json:"layer"`
		ParentNode int      `json:"parentnodeid"`
		Status     string   `json:"status"`
		BeginTime  jsonText `json:"begintime"`
		EndTime    jsonText `json:"endtime"`
		OpenLock   int      `json:"openlock"`
		Attachment struct {
			Data []interface{} `json:"data"`
		} `json:"attachment"`
	}
	var response struct {
		Data []struct {
			ChatID  string `json:"chatid"`
			IsStart bool   `json:"isstart"`
			BbsID   string `json:"bbsid"`
			Course  struct {
				Data []struct {
					Knowledge struct {
						Data []chapterKnowledge `json:"data"`
					} `json:"knowledge"`
				} `json:"data"`
			} `json:"course"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(chapter), &response); err != nil {
		return ChapterList{}, false, fmt.Errorf("[%s] 解析课程章节失败: %w", cache.Name, err)
	}
	if len(response.Data) == 0 {
		return ChapterList{}, false, fmt.Errorf("[%s] 课程章节响应缺少 data", cache.Name)
	}
	chapterData := response.Data[0]
	if len(chapterData.Course.Data) == 0 {
		return ChapterList{}, false, fmt.Errorf("[%s] 课程章节响应缺少 course.data", cache.Name)
	}

	knowledgeData := chapterData.Course.Data[0].Knowledge.Data
	knowledgeItems := make([]KnowledgeItem, 0, len(knowledgeData))
	for _, item := range knowledgeData {
		knowledgeItems = append(knowledgeItems, KnowledgeItem{
			JobCount:     item.JobCount,
			IsReview:     item.IsReview,
			Attachment:   item.Attachment.Data,
			IndexOrder:   item.IndexOrder,
			Name:         item.Name,
			ID:           item.ID,
			Label:        item.Label,
			Layer:        item.Layer,
			ParentNodeID: item.ParentNode,
			Status:       item.Status,
			BeginTime:    string(item.BeginTime),
			EndTime:      string(item.EndTime),
			OpenLock:     item.OpenLock,
		})
	}
	chaptersList = ChapterList{
		ChatID:    chapterData.ChatID,
		IsStart:   chapterData.IsStart,
		Bbsid:     chapterData.BbsID,
		Knowledge: knowledgeItems,
	}
	if len(chaptersList.Knowledge) == 0 {
		utils.Print(utils.DEBUG, "["+cache.Name+"] "+"["+chaptersList.ChatID+"] "+" 课程章节为空")
		return ChapterList{}, false, errors.New("[" + cache.Name + "] " + "[" + chaptersList.ChatID + "] " + " 课程章节为空")
	}
	sort.Slice(chaptersList.Knowledge, func(i, j int) bool {
		iLabelParts := strings.Split(chaptersList.Knowledge[i].Label, ".")
		jLabelParts := strings.Split(chaptersList.Knowledge[j].Label, ".")
		for k := range iLabelParts {
			if k >= len(jLabelParts) {
				return false
			}
			iv, _ := strconv.Atoi(iLabelParts[k])
			jv, _ := strconv.Atoi(jLabelParts[k])
			if iv != jv {
				return iv < jv
			}
		}
		return len(iLabelParts) < len(jLabelParts)
	})
	utils.Print(utils.DEBUG, "["+cache.Name+"] "+"获取课程章节成功 (共 ", utils.Yellow, strconv.Itoa(len(chaptersList.Knowledge)), utils.Default, " 个) ")
	return chaptersList, true, nil
}

func isHTTP403(err error) bool {
	return IsHTTPStatus(err, 403)
}

func IsHTTPStatus(err error, status int) bool {
	var remoteErr *api.RemoteError
	return errors.As(err, &remoteErr) && remoteErr.StatusCode == status
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
