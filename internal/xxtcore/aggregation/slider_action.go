package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"regexp"
	"strings"

	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/ocr"
)

type XueXiTSlider struct {
	CaptchaId string `json:"captchaId"`
	Referer   string `json:"referer"`
}

var ErrSliderCaptchaFailed = errors.New("滑块验证码自动处理失败")

type SliderPrompt struct {
	Challenge  *xuexitongApi.SliderChallenge `json:"-"`
	Token      string                        `json:"-"`
	Background []byte                        `json:"-"`
	Cutout     []byte                        `json:"-"`
	Width      int                           `json:"width"`
	Height     int                           `json:"height"`
}

func (slider *XueXiTSlider) PrepareContext(ctx context.Context, cache *xuexitongApi.Session) (SliderPrompt, error) {
	challenge := xuexitongApi.NewSliderChallenge(slider.CaptchaId, slider.Referer)
	captchaInfo, err := cache.SliderConfigContext(ctx, challenge)
	if err != nil {
		return SliderPrompt{}, err
	}
	var conf struct {
		Time      json.Number `json:"t"`
		CaptchaID string      `json:"captchaId"`
	}
	if err := decodeSliderResponse(captchaInfo, &conf); err != nil {
		return SliderPrompt{}, err
	}
	if conf.Time == "" || conf.CaptchaID != slider.CaptchaId {
		return SliderPrompt{}, errors.New("滑块验证码配置缺少匹配的 captchaId 或时间")
	}
	captchaImgResult, err := cache.SliderImageContext(ctx, challenge, conf.Time.String())
	if err != nil {
		return SliderPrompt{}, err
	}
	type CaptchaResponse struct {
		Token               string `json:"token"`
		ImageVerificationVo struct {
			Type        string `json:"type"`
			ShadeImage  string `json:"shadeImage"`
			CutoutImage string `json:"cutoutImage"`
		} `json:"imageVerificationVo"`
	}
	var resp CaptchaResponse
	if err := decodeSliderResponse(captchaImgResult, &resp); err != nil {
		return SliderPrompt{}, err
	}
	if resp.Token == "" || resp.ImageVerificationVo.ShadeImage == "" || resp.ImageVerificationVo.CutoutImage == "" {
		return SliderPrompt{}, errors.New("滑块图片响应缺少 token 或图片地址")
	}

	shapeImg, err := cache.FetchSliderImageForChallengeContext(ctx, resp.ImageVerificationVo.ShadeImage, slider.Referer)
	if err != nil {
		return SliderPrompt{}, err
	}
	cutoutImg, err := cache.FetchSliderImageForChallengeContext(ctx, resp.ImageVerificationVo.CutoutImage, slider.Referer)
	if err != nil {
		return SliderPrompt{}, err
	}
	background, err := encodeSliderImage(shapeImg)
	if err != nil {
		return SliderPrompt{}, err
	}
	cutout, err := encodeSliderImage(cutoutImg)
	if err != nil {
		return SliderPrompt{}, err
	}
	bounds := shapeImg.Bounds()
	return SliderPrompt{Challenge: challenge, Token: resp.Token, Background: background, Cutout: cutout, Width: bounds.Dx(), Height: bounds.Dy()}, nil
}

func encodeSliderImage(img image.Image) ([]byte, error) {
	var output bytes.Buffer
	if err := png.Encode(&output, img); err != nil {
		return nil, fmt.Errorf("编码滑块图片失败: %w", err)
	}
	return output.Bytes(), nil
}

func SubmitSliderCaptchaContext(ctx context.Context, cache *xuexitongApi.Session, challenge *xuexitongApi.SliderChallenge, token string, x int) (string, error) {
	passResult, err := cache.CheckSliderContext(ctx, challenge, token, fmt.Sprintf("%d", x))
	if err != nil {
		return "", err
	}
	return parseSliderValidate(passResult)
}

func decodeSliderResponse(raw string, target any) error {
	match := regexp.MustCompile(`(?s)^\s*cx_captcha_function\((\{.*\})\);?\s*$`).FindStringSubmatch(raw)
	if len(match) != 2 {
		return fmt.Errorf("滑块响应缺少 JSONP: %s", responseSummary(raw))
	}
	if err := json.Unmarshal([]byte(match[1]), target); err != nil {
		return fmt.Errorf("解析滑块响应失败: %w", err)
	}
	return nil
}

func parseSliderValidate(passResult string) (string, error) {
	var response struct {
		Result    *bool  `json:"result"`
		ExtraData string `json:"extraData"`
	}
	if err := decodeSliderResponse(passResult, &response); err != nil {
		return "", err
	}
	if response.Result == nil {
		return "", fmt.Errorf("滑块响应缺少 result: %s", passResult)
	}
	if !*response.Result {
		return "", fmt.Errorf("%w: %s", ErrSliderCaptchaFailed, passResult)
	}
	var extra struct {
		Validate string `json:"validate"`
	}
	if err := json.Unmarshal([]byte(response.ExtraData), &extra); err != nil {
		return "", fmt.Errorf("滑块验证 extraData 无效: %w", err)
	}
	if extra.Validate == "" {
		return "", errors.New("滑块验证响应缺少 validate")
	}
	return extra.Validate, nil
}

func (slider *XueXiTSlider) PassContext(ctx context.Context, cache *xuexitongApi.Session) (string, error) {
	prompt, err := slider.PrepareContext(ctx, cache)
	if err != nil {
		return "", err
	}
	background, _, err := image.Decode(bytes.NewReader(prompt.Background))
	if err != nil {
		return "", err
	}
	cutout, _, err := image.Decode(bytes.NewReader(prompt.Cutout))
	if err != nil {
		return "", err
	}
	x, err := ocr.SlideOffset(ctx, background, cutout)
	if err != nil {
		return "", err
	}
	return SubmitSliderCaptchaContext(ctx, cache, prompt.Challenge, prompt.Token, x)
}

func responseSummary(value string) string {
	const limit = 256
	summary := strings.Join(strings.Fields(value), " ")
	if len(summary) > limit {
		return summary[:limit] + "..."
	}
	return summary
}
