package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

const (
	captchaMaxAttempts = 5
	captchaRetryDelay  = 5 * time.Second
)

type SliderChallenge struct {
	CaptchaID, Referer, Version, RunEnv, IV string
}

func NewSliderChallenge(captchaID, referer string) *SliderChallenge {
	iv := md5.Sum([]byte(captchaID + "slide" + strconv.FormatInt(time.Now().UnixMilli(), 10) + uuid.NewString()))
	return &SliderChallenge{CaptchaID: captchaID, Referer: referer, Version: "1.1.20", RunEnv: "10", IV: hex.EncodeToString(iv[:])}
}

func (cache *Session) FetchImageCaptchaContext(ctx context.Context) (image.Image, error) {
	ctx = ensureCtx(ctx)
	res, err := doCaptchaRequest(ctx, cache.requestClient(), func() (*http.Request, error) {
		return cache.newCaptchaRequest(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com/processVerifyPng.ac?t="+strconv.FormatInt(time.Now().UnixMilli(), 10), nil, "", true)
	}, captchaRetryDelay)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("验证码图片 HTTP 状态异常: %d", res.StatusCode)
	}
	if mediaType, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || mediaType != "image/png" {
		return nil, fmt.Errorf("验证码图片 Content-Type 异常: %q", res.Header.Get("Content-Type"))
	}
	img, _, err := image.Decode(res.Body)
	if err != nil {
		return nil, fmt.Errorf("解析验证码图片失败: %w", err)
	}
	return img, nil
}

func (cache *Session) VerifyImageCaptchaContext(ctx context.Context, code string) (bool, error) {
	ctx = ensureCtx(ctx)
	res, err := doCaptchaRequest(ctx, cache.noRedirectRequestClient(), func() (*http.Request, error) {
		req, err := cache.newCaptchaRequest(ctx, http.MethodPost, "https://mooc1-api.chaoxing.com/html/processVerify.ac", strings.NewReader(url.Values{"app": {"0"}, "ucode": {code}}.Encode()), "", true)
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		return req, err
	}, captchaRetryDelay)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	switch res.StatusCode {
	case http.StatusFound:
		return true, nil
	case http.StatusAccepted:
		return false, nil
	default:
		return false, fmt.Errorf("验证码校验 HTTP 状态异常: %d", res.StatusCode)
	}
}

func validateSliderChallenge(c *SliderChallenge) error {
	if c == nil || c.CaptchaID == "" || c.Version == "" || c.RunEnv == "" || c.IV == "" {
		return errors.New("滑块验证码缺少 challenge 参数")
	}
	return nil
}

func (cache *Session) SliderConfigContext(ctx context.Context, challenge *SliderChallenge) (string, error) {
	if err := validateSliderChallenge(challenge); err != nil {
		return "", err
	}
	return cache.sliderGetContext(ctx, "/captcha/get/conf", url.Values{
		"callback": {"cx_captcha_function"}, "captchaId": {challenge.CaptchaID}, "_": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	}, challenge.Referer)
}

func (cache *Session) SliderImageContext(ctx context.Context, challenge *SliderChallenge, serverTime string) (string, error) {
	if err := validateSliderChallenge(challenge); err != nil {
		return "", err
	}
	serverTimeInt, err := strconv.ParseInt(serverTime, 10, 64)
	if err != nil || serverTimeInt <= 0 || serverTimeInt > 1<<63-1-300000 {
		return "", fmt.Errorf("滑块验证码服务器时间无效: %q", serverTime)
	}
	keyHash := md5.Sum([]byte(serverTime + uuid.NewString()))
	captchaKey := hex.EncodeToString(keyHash[:])
	tokenHash := md5.Sum([]byte(serverTime + challenge.CaptchaID + "slide" + captchaKey))
	return cache.sliderGetContext(ctx, "/captcha/get/verification/image", url.Values{
		"callback": {"cx_captcha_function"}, "captchaId": {challenge.CaptchaID}, "type": {"slide"},
		"version": {challenge.Version}, "captchaKey": {captchaKey},
		"token":   {hex.EncodeToString(tokenHash[:]) + ":" + strconv.FormatInt(serverTimeInt+300000, 10)},
		"referer": {challenge.Referer}, "iv": {challenge.IV}, "_": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	}, challenge.Referer)
}

func (cache *Session) CheckSliderContext(ctx context.Context, challenge *SliderChallenge, token, xPoint string) (string, error) {
	if err := validateSliderChallenge(challenge); err != nil {
		return "", err
	}
	x, err := strconv.Atoi(xPoint)
	if err != nil {
		return "", errors.New("滑块坐标必须为整数")
	}
	return cache.sliderGetContext(ctx, "/captcha/check/verification/result", url.Values{
		"callback": {"cx_captcha_function"}, "captchaId": {challenge.CaptchaID}, "type": {"slide"},
		"token": {token}, "textClickArr": {fmt.Sprintf(`[{"x":%d}]`, x)}, "coordinate": {`[]`},
		"runEnv": {challenge.RunEnv}, "version": {challenge.Version}, "t": {"a"}, "iv": {challenge.IV},
		"_": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	}, challenge.Referer)
}

func (cache *Session) sliderGetContext(ctx context.Context, path string, query url.Values, referer string) (string, error) {
	ctx = ensureCtx(ctx)
	res, err := doCaptchaRequest(ctx, cache.requestClient(), func() (*http.Request, error) {
		return cache.newCaptchaRequest(ctx, http.MethodGet, "https://captcha.chaoxing.com"+path+"?"+query.Encode(), nil, referer, true)
	}, captchaRetryDelay)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("读取滑块验证码响应失败: %w", err)
	}
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return "", &RemoteError{Operation: "滑块验证码请求", StatusCode: res.StatusCode, ContentType: res.Header.Get("Content-Type"), BodySummary: responseSummary(body)}
	}
	return string(body), nil
}

func (cache *Session) FetchSliderImageForChallengeContext(ctx context.Context, imgURL, referer string) (image.Image, error) {
	ctx = ensureCtx(ctx)
	res, err := doCaptchaRequest(ctx, cache.noRedirectRequestClient(), func() (*http.Request, error) {
		return cache.newCaptchaRequest(ctx, http.MethodGet, imgURL, nil, referer, false)
	}, captchaRetryDelay)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("滑块图片 HTTP 状态异常: %d", res.StatusCode)
	}
	img, _, err := image.Decode(res.Body)
	if err != nil {
		return nil, fmt.Errorf("图片解码失败: %w", err)
	}
	return img, nil
}

func (cache *Session) newCaptchaRequest(ctx context.Context, method, target string, body io.Reader, referer string, sessionCookies bool) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", CxKittyUserAgent())
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,en-US;q=0.9")
	req.Header.Set("X-Requested-With", "com.chaoxing.mobile")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if sessionCookies {
		addCookies(req, cache.cookies)
	}
	return req, nil
}

func doCaptchaRequest(ctx context.Context, client *http.Client, request func() (*http.Request, error), delay time.Duration) (*http.Response, error) {
	ctx = ensureCtx(ctx)
	for attempt := 0; attempt < captchaMaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := request()
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err == nil {
			return res, nil
		}
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if !isCaptchaConnectionError(err) || attempt == captchaMaxAttempts-1 {
			return nil, err
		}
		if err := waitForRetry(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("验证码连接重试次数已耗尽")
}

func isCaptchaConnectionError(err error) bool {
	var opErr *net.OpError
	var dnsErr *net.DNSError
	return errors.As(err, &opErr) || errors.As(err, &dnsErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
