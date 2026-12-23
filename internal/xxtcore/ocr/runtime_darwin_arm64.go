//go:build darwin && arm64 && cgo

package ocr

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"

	ort "github.com/yalue/onnxruntime_go"
)

//go:embed runtime/onnxruntime_darwin_arm64.dylib.1.20.1.gz
var runtimeLibraryData []byte

const runtimeLibraryName = "onnxruntime_darwin_arm64.dylib.1.20.1"

var session *ort.DynamicAdvancedSession

func writeRuntime() (string, func(), error) {
	reader, err := gzip.NewReader(bytes.NewReader(runtimeLibraryData))
	if err != nil {
		return "", nil, diagnostic("Runtime 解压", runtimeLibraryName, err)
	}
	defer reader.Close()
	dir, err := os.MkdirTemp("", "yatori-onnx-")
	if err != nil {
		return "", nil, diagnostic("Runtime 临时目录", "创建每进程独立目录失败", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, runtimeLibraryName)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0500)
	if err != nil {
		cleanup()
		return "", nil, diagnostic("Runtime 写入", fmt.Sprintf("路径=%s 创建不可变副本失败", path), err)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(file, hash), reader)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		cleanup()
		return "", nil, diagnostic("Runtime 写入", path, err)
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != expectedDarwinArm64RuntimeSHA256 {
		cleanup()
		return "", nil, diagnostic("Runtime 校验", fmt.Sprintf("路径=%s 预期 sha256=%s 实际 sha256=%s", path, expectedDarwinArm64RuntimeSHA256, actual), nil)
	}
	return path, cleanup, nil
}

func initRuntime() error {
	if actual := sha256Hex(modelData); actual != expectedModelSHA256 {
		return diagnostic("模型校验", fmt.Sprintf("路径=内嵌 model/common_old.onnx 预期 sha256=%s 实际 sha256=%s", expectedModelSHA256, actual), nil)
	}
	runtimePath, cleanup, err := writeRuntime()
	if err != nil {
		return err
	}
	if err := func() error {
		ort.SetSharedLibraryPath(runtimePath)
		if err := ort.InitializeEnvironment(); err != nil {
			return diagnostic("Runtime 初始化", fmt.Sprintf("平台=%s/%s 动态库路径=%s", runtime.GOOS, runtime.GOARCH, runtimePath), err)
		}
		actualVersion := ort.GetVersion()
		if actualVersion != expectedDarwinArm64RuntimeVer {
			return diagnostic("Runtime 版本校验", fmt.Sprintf("动态库路径=%s 预期版本=%s 实际版本=%s", runtimePath, expectedDarwinArm64RuntimeVer, actualVersion), nil)
		}
		created, err := ort.NewDynamicAdvancedSessionWithONNXData(modelData, []string{"input1"}, []string{"output"}, nil)
		if err != nil {
			return diagnostic("Session 创建", fmt.Sprintf("模型=内嵌 model/common_old.onnx 输入=input1 输出=output Runtime=%s", actualVersion), err)
		}
		session = created
		return nil
	}(); err != nil {
		cleanup()
		return err
	}
	cleanup()
	return nil
}

func recognizeInput(ctx context.Context, img image.Image, inputData []float32, width int) (result string, err error) {
	bounds := img.Bounds()
	input, err := ort.NewTensor[float32](ort.NewShape(1, 1, 64, int64(width)), inputData)
	if err != nil {
		return "", diagnostic("输入 Tensor 创建", fmt.Sprintf("输入=input1 shape=%v dtype=float32 图片 bounds=%v", ort.NewShape(1, 1, 64, int64(width)), bounds), err)
	}
	inputShape := input.GetShape()
	defer func() {
		if destroyErr := input.Destroy(); destroyErr != nil {
			err = errors.Join(err, diagnostic("输入 Tensor 释放", fmt.Sprintf("输入 shape=%v", inputShape), destroyErr))
		}
	}()

	outputs := []ort.Value{nil}
	if err := session.Run([]ort.Value{input}, outputs); err != nil {
		return "", diagnostic("Session 推理", fmt.Sprintf("输入=input1 shape=%v dtype=float32 输出=output 图片 bounds=%v", input.GetShape(), bounds), err)
	}
	if outputs[0] == nil {
		return "", diagnostic("输出", "Runtime 返回空 output", nil)
	}
	output, ok := outputs[0].(*ort.Tensor[int64])
	if !ok {
		outputValue := outputs[0]
		outputShape := outputs[0].GetShape()
		defer func() {
			if destroyErr := outputValue.Destroy(); destroyErr != nil {
				err = errors.Join(err, diagnostic("输出释放", fmt.Sprintf("输出类型=%T shape=%v", outputValue, outputShape), destroyErr))
			}
		}()
		return "", diagnostic("输出类型", fmt.Sprintf("预期=int64 实际=%T shape=%v", outputValue, outputShape), nil)
	}
	outputShape := output.GetShape()
	defer func() {
		if destroyErr := output.Destroy(); destroyErr != nil {
			err = errors.Join(err, diagnostic("输出 Tensor 释放", fmt.Sprintf("输出 shape=%v dtype=int64", outputShape), destroyErr))
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return decode(output.GetShape(), output.GetData())
}

const expectedDarwinArm64RuntimeSHA256 = "530cdb5a0de774677d369a83ec8912b0242e9769acd12d34b61412ee6ae368ae"
const expectedDarwinArm64RuntimeVer = "1.20.1"
