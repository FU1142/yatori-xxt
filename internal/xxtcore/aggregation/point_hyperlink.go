package aggregation

import (
	"context"
	"errors"

	"github.com/thedevsaddam/gojsonq"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func ExecuteHyperlink(cache *api.Session, p *api.HyperlinkPoint) (string, error) {
	return ExecuteHyperlinkContext(context.Background(), cache, p)
}

func ExecuteHyperlinkContext(ctx context.Context, cache *api.Session, p *api.HyperlinkPoint) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	report, err := cache.SubmitHyperlinkProgressRequestContext(ctx, p, 3, nil)
	if err != nil {
		if IsHTTPStatus(err, 500) {
			if authErr := Reauthenticate(ctx, cache); authErr != nil {
				return "", authErr
			}
			report, err = cache.SubmitHyperlinkProgressRequestContext(ctx, p, 3, nil)
		}
	}
	if err != nil {
		return "", err
	}
	flag, ok := gojsonq.New().JSONString(report).Find("status").(bool)
	if !ok {
		return "", errors.New("外链提交响应缺少布尔 status")
	}

	if !flag {
		return "", errors.New("外链进度被学习通拒绝: " + report)
	}
	return report, nil
}
