package aggregation

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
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
	report, err := executeDocument(p, reportDocument, func() error { return Reauthenticate(ctx, cache) })
	return report, err
}

func executeDocument(p *api.DocumentPoint, reportDocument func() (string, error), relogin func() error) (string, error) {
	report, err := reportDocument()
	if err != nil && IsHTTPStatus(err, 500) {
		if err := relogin(); err != nil {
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

	if flag {
		utils.Print(utils.DEBUG, "(", p.Title, ")提交成功")
	} else {
		utils.Print(utils.DEBUG, "(", p.Title, ")文档无法正常学习：返回：(", response.Msg, ")")
		return "", fmt.Errorf("文档进度被学习通拒绝: %v", response.Msg)
	}
	return report, nil
}
