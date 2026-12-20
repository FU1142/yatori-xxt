package aggregation

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/ocr"
)

const (
	imageCaptchaAttempts  = 6
	sliderCaptchaAttempts = 3
	captchaRetryDelay     = 5 * time.Second
	captchaOCRCooldown    = 5 * time.Minute
)

var captchaOCR = ocr.RecognizeContext

var captchaOCRGate = make(chan struct{}, 1)

type ocrErrorLoggerKey struct{}
type ocrResultLoggerKey struct{}

func WithOCRErrorLogger(ctx context.Context, logger func(error)) context.Context {
	return context.WithValue(ctx, ocrErrorLoggerKey{}, logger)
}

func notifyOCRError(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if logger, ok := ctx.Value(ocrErrorLoggerKey{}).(func(error)); ok && logger != nil {
		logger(err)
	}
}

func WithOCRResultLogger(ctx context.Context, logger func(string)) context.Context {
	return context.WithValue(ctx, ocrResultLoggerKey{}, logger)
}

func notifyOCRResult(ctx context.Context, result string) {
	if logger, ok := ctx.Value(ocrResultLoggerKey{}).(func(string)); ok && logger != nil {
		logger(result)
	}
}

type CaptchaRetryError struct {
	Kind     string
	Attempts int
	LastErr  error
}

func (e *CaptchaRetryError) Error() string {
	if e.LastErr == nil {
		return fmt.Sprintf("%s重试 %d 次后仍未通过", e.Kind, e.Attempts)
	}
	return fmt.Sprintf("%s重试 %d 次后仍未通过: %v", e.Kind, e.Attempts, e.LastErr)
}

func (e *CaptchaRetryError) Unwrap() error {
	return e.LastErr
}

func retryCaptcha(ctx context.Context, kind string, attempts int, attempt func() (bool, error)) error {
	if attempts <= 0 {
		return &CaptchaRetryError{Kind: kind, Attempts: attempts, LastErr: errors.New("未配置重试次数")}
	}
	var lastErr error
	for index := 0; index < attempts; index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		passed, err := attempt()
		if passed {
			return nil
		}
		if err != nil {
			return err
		} else {
			lastErr = errors.New("验证码被拒绝")
		}
	}
	return &CaptchaRetryError{Kind: kind, Attempts: attempts, LastErr: lastErr}
}

func SolveImageCaptchaContext(ctx context.Context, cache *xuexitongApi.Session) error {
	return passImageCaptcha(ctx, cache)
}

func passImageCaptcha(ctx context.Context, cache *xuexitongApi.Session) error {
	return solveImageCaptcha(ctx, cache.FetchImageCaptchaContext, cache.VerifyImageCaptchaContext, waitCaptcha)
}

func waitCaptcha(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func solveImageCaptcha(ctx context.Context, fetch func(context.Context) (image.Image, error), submit func(context.Context, string) (bool, error), wait func(context.Context, time.Duration) error) error {
	attempt := 0
	ocrFailures := 0
	for attempt < imageCaptchaAttempts {
		if err := ctx.Err(); err != nil {
			return err
		}
		attempt++
		if err := wait(ctx, captchaRetryDelay); err != nil {
			return err
		}
		img, err := fetch(ctx)
		if err != nil {
			return err
		}
		code, err := runCaptchaOCR(ctx, img)
		if err != nil {
			ocrFailures++
			if ocrFailures%2 == 0 && attempt < imageCaptchaAttempts {
				if err := wait(ctx, captchaOCRCooldown); err != nil {
					return err
				}
			}
			continue
		}
		notifyOCRResult(ctx, fmt.Sprintf("图片验证码识别成功 attempt=%d value=%s", attempt, code))
		passed, err := submit(ctx, code)
		if err != nil || passed {
			if passed {
				return nil
			}
			return err
		}
		if err := wait(ctx, captchaRetryDelay); err != nil {
			return err
		}
	}
	return &CaptchaRetryError{Kind: "图片验证码", Attempts: imageCaptchaAttempts, LastErr: errors.New("验证码被拒绝或 OCR 连续失败")}
}

func runCaptchaOCR(ctx context.Context, img image.Image) (code string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			code = ""
			err = ocr.NewPanicError("推理", recovered)
		}
		notifyOCRError(ctx, err)
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case captchaOCRGate <- struct{}{}:
	}
	defer func() { <-captchaOCRGate }()
	code, err = captchaOCR(ctx, img)
	if err == nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
	}
	return code, err
}

func passSliderCaptcha(ctx context.Context, cache *xuexitongApi.Session, slider *XueXiTSlider) (string, error) {
	return solveSliderCaptcha(ctx, func(ctx context.Context) (string, error) {
		return slider.PassContext(ctx, cache)
	})
}

func solveSliderCaptcha(ctx context.Context, attempt func(context.Context) (string, error)) (string, error) {
	var validate string
	err := retryCaptcha(ctx, "滑块验证码", sliderCaptchaAttempts, func() (bool, error) {
		value, err := attempt(ctx)
		if errors.Is(err, ErrSliderCaptchaFailed) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if value == "" {
			return false, errors.New("滑块验证成功响应缺少 validate")
		}
		validate = value
		return true, nil
	})
	return validate, err
}
