//go:build !linux || !amd64 || !cgo

package ocr

import (
	"context"
	"fmt"
	"image"
	"runtime"
)

func initRuntime() error {
	return diagnostic("初始化", fmt.Sprintf("文字识别需要 linux/amd64 且启用 CGO，当前平台为 %s/%s", runtime.GOOS, runtime.GOARCH), nil)
}

func recognizeInput(context.Context, image.Image, []float32, int) (string, error) {
	return "", initRuntime()
}
