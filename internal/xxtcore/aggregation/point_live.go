package aggregation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/thedevsaddam/gojsonq"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

func ExecuteLiveContext(ctx context.Context, cache *api.Session, p *api.LivePoint) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	report1, err1 := cache.SubmitLiveProgressRequestContext(ctx, p, 3, nil)

	if err1 != nil && IsHTTPStatus(err1, 500) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		report1, err1 = cache.SubmitLiveProgressRequestContext(ctx, p, 3, nil)
	}

	if err1 != nil {
		return "", err1
	}

	if strings.Contains(report1, "@success") {
		utils.Print(utils.DEBUG, "(", p.Title, ")提交成功")
	} else {
		utils.Print(utils.DEBUG, "(", p.Title, ")外链任务点无法正常学习：返回：(", gojsonq.New().JSONString(report1).Find("msg"), ")")
		return "", fmt.Errorf("直播进度被学习通拒绝: %s", report1)
	}
	return report1, nil
}

func LiveCreateRelationContext(ctx context.Context, cache *api.Session, p *api.LivePoint) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	report, err := cache.CreateLiveRelationRequestContext(ctx, p, 3, nil)

	if err != nil && IsHTTPStatus(err, 500) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		report, err = cache.CreateLiveRelationRequestContext(ctx, p, 3, nil)
	}

	if err != nil {
		return "", err
	}
	status, ok := gojsonq.New().JSONString(report).Find("status").(bool)
	if !ok {
		return "", errors.New("创建直播关系响应缺少布尔 status")
	}
	if !status {
		return "", errors.New(report)
	}
	return report, nil
}

func PullLiveInfoContext(ctx context.Context, cache *api.Session, p *api.LivePoint) error {
	if ctx == nil {
		ctx = context.Background()
	}
	liveData, err1 := cache.FetchLiveInfoRequestContext(ctx, p, 3, nil)

	if err1 != nil && IsHTTPStatus(err1, 500) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return authErr
		}
		liveData, err1 = cache.FetchLiveInfoRequestContext(ctx, p, 3, nil)
	}

	if err1 != nil {
		return err1
	}

	if gojsonq.New().JSONString(liveData).Find("status").(bool) {
		percentValue := gojsonq.New().JSONString(liveData).Find("temp.data.percentValue")
		if percentValue != nil {
			p.VideoCompletePercent = percentValue.(float64)
		}
		videoDuration := gojsonq.New().JSONString(liveData).Find("temp.data.duration")
		if videoDuration != nil {
			p.VideoDuration = int(videoDuration.(float64))
		}
		liveStatusCode := gojsonq.New().JSONString(liveData).Find("temp.data.liveStatus")
		if liveStatusCode != nil {
			p.LiveStatusCode = int(liveStatusCode.(float64))
		}
	}
	return nil
}
