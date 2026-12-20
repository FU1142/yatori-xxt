package course

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

const maxChapterCardsBytes = 16 << 20

var chapterCardsHTTPClient = xxt.NewHTTPClient(nil)

type chapterCardsHTTPError struct {
	StatusCode int
}

func (e *chapterCardsHTTPError) Error() string {
	return fmt.Sprintf("拉取章节卡片失败: HTTP %d", e.StatusCode)
}

func chapterCardsClient(_ *xuexitongApi.Session) *http.Client {
	return chapterCardsHTTPClient
}

func fetchChapterCardsContext(ctx context.Context, cache *xuexitongApi.Session, nodes []int, index, courseID int) ([]aggregation.Card, error) {
	if index < 0 || index >= len(nodes) {
		return nil, fmt.Errorf("章节索引越界: %d", index)
	}
	query := url.Values{
		"id":       {strconv.Itoa(nodes[index])},
		"courseid": {strconv.Itoa(courseID)},
		"fields":   {"id,parentnodeid,indexorder,label,layer,name,begintime,createtime,lastmodifytime,status,jobUnfinishedCount,clickcount,openlock,card.fields(id,knowledgeid,title,knowledgeTitile,description,cardorder).contentcard(all)"},
		"view":     {"json"},
		"token":    {"4faa8662c59590c6f43ae9fe5b002b42"},
		"_time":    {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	}
	target := "https://mooc1-api.chaoxing.com/gas/knowledge?" + query.Encode()
	response, err := xxt.DoWithHeaders(ctx, chapterCardsClient(cache), cache, http.MethodGet, target, nil, http.Header{
		"User-Agent":      {xuexitongApi.GetUA("mobile")},
		"Accept":          {"*/*"},
		"Accept-Language": {"zh_CN"},
	})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, &chapterCardsHTTPError{StatusCode: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxChapterCardsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxChapterCardsBytes {
		return nil, errorsResponseTooLarge
	}
	if strings.Contains(string(body), "请输入验证码") || strings.Contains(string(body), "请输入图片中的验证码") {
		return nil, fmt.Errorf("拉取章节卡片失败: 触发验证码")
	}
	var payload struct {
		Data []struct {
			Card struct {
				Data []aggregation.Card `json:"data"`
			} `json:"card"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析章节卡片失败: %w", err)
	}
	if len(payload.Data) == 0 {
		return []aggregation.Card{}, nil
	}
	return payload.Data[0].Card.Data, nil
}
