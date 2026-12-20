package ocr

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"sync"
)

//go:embed model/common_old.onnx
var modelData []byte

const (
	expectedModelSHA256   = "b1d5e1344954355b10b40632062b8a9def06bcc33229fb667274662bf31dcf3f"
	expectedRuntimeSHA256 = "6c1585d1bbf45b0712ea4a21b705c5fcb4ba04ff2e30f1fbf81a49faf658638f"
	expectedRuntimeVer    = "1.32.0"
)

var (
	initOnce    sync.Once
	initErr     error
	sessionGate = make(chan struct{}, 1)
)

func Init() error {
	initOnce.Do(func() {
		initErr = initRuntime()
	})
	return initErr
}

func RecognizeContext(ctx context.Context, img image.Image) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = "", NewPanicError("推理", recovered)
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	inputData, width, err := captchaInput(ctx, img)
	if err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case sessionGate <- struct{}{}:
	}
	defer func() { <-sessionGate }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := Init(); err != nil {
		return "", err
	}
	return recognizeInput(ctx, img, inputData, width)
}

func decode(shape []int64, values []int64) (string, error) {
	if len(shape) != 2 || shape[0] != 1 || shape[1] <= 0 {
		return "", diagnostic("输出解码", fmt.Sprintf("输出 shape=%v dtype=int64 buffer_length=%d，预期 [1, sequence]", shape, len(values)), nil)
	}
	if expected := shape[1]; expected != int64(len(values)) {
		return "", diagnostic("输出解码", fmt.Sprintf("输出 shape=%v 需要 %d 个元素，实际 %d 个", shape, expected, len(values)), nil)
	}
	var result strings.Builder
	chars := strings.TrimSpace(getCharCode())
	var mapping []string
	if err := parseCharCode(chars, &mapping); err != nil {
		return "", diagnostic("字符表解析", "旧模型字符表 JSON 解析失败", err)
	}
	var last int64
	for position, value := range values {
		if value == last {
			continue
		}
		last = value
		if value == 0 {
			continue
		}
		if value < 0 || value >= int64(len(mapping)) {
			return "", diagnostic("输出解码", fmt.Sprintf("输出 shape=%v position=%d raw_index=%d 字符表长度=%d", shape, position, value, len(mapping)), nil)
		}
		result.WriteString(mapping[value])
	}
	return result.String(), nil
}

func parseCharCode(raw string, target *[]string) error {
	return json.Unmarshal([]byte(raw), target)
}

func sha256Hex(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
