package aggregation

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func ExecuteDocumentContext(ctx context.Context, cache *api.Session, p *api.DocumentPoint) (string, error) {
	reportDocument := func() (string, error) {
		return cache.SubmitDocumentProgressRequestContext(ctx, p, 3, nil)
	}
	if p.Type == api.InsertBook {
		reportDocument = func() (string, error) {
			return cache.SubmitBookProgressRequestContext(ctx, p, 3, nil)
		}
	} else if p.Type == api.InsertReadV2 {
		reportDocument = func() (string, error) {
			return cache.SubmitReadProgressRequestContext(ctx, p, 3, nil)
		}
	}
	report, err := reportDocument()
	if err != nil && IsHTTPStatus(err, 500) {
		if err := Reauthenticate(ctx, cache); err != nil {
			return "", err
		}
		report, err = reportDocument()
	}

	if err != nil {
		return "", err
	}
	var response struct {
		Status json.RawMessage `json:"status"`
		Msg    any             `json:"msg"`
	}
	if err := json.Unmarshal([]byte(report), &response); err != nil {
		return "", fmt.Errorf("解析文档提交响应失败: %w", err)
	}
	if len(response.Status) == 0 || string(response.Status) == "null" {
		return "", fmt.Errorf("解析文档提交响应失败: 缺少 status")
	}
	var flag bool
	if err := json.Unmarshal(response.Status, &flag); err != nil {
		return "", fmt.Errorf("解析文档提交响应失败: status 不是布尔值: %w", err)
	}

	if !flag {
		return "", fmt.Errorf("文档进度被学习通拒绝: %v", response.Msg)
	}
	return report, nil
}
