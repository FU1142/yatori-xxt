package api

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

const (
	KEY             = "u2oh6Vu^HWe4_AES"
	APP_VERSION     = "6.7.2"
	DEVICE_VENDOR   = "MI10"
	BUILD           = "10941_314"
	ANDROID_VERSION = "Android 16"
)

var IMEI = utils.TokenHex(16)

type Session struct {
	Name, Password, UserID string
	JsonContent            map[string]interface{}
	cookies                []*http.Cookie
	examUAMu               sync.RWMutex
	examUA                 string
}

func (cache *Session) examUserAgent() string {
	cache.examUAMu.RLock()
	defer cache.examUAMu.RUnlock()
	if cache.examUA != "" {
		return cache.examUA
	}
	return GetUA("mobile")
}

func (cache *Session) SetExamUserAgent(value string) {
	cache.examUAMu.Lock()
	cache.examUA = value
	cache.examUAMu.Unlock()
}

func (cache *Session) GetCookies() []*http.Cookie        { return cache.cookies }
func (cache *Session) SetCookies(cookies []*http.Cookie) { cache.cookies = cookies }

func (cache *Session) Clone() *Session {
	if cache == nil {
		return nil
	}
	clone := &Session{
		Name: cache.Name, Password: cache.Password, UserID: cache.UserID,
		examUA: cache.examUserAgent(),
	}
	for _, cookie := range cache.cookies {
		if cookie != nil {
			cp := *cookie
			clone.cookies = append(clone.cookies, &cp)
		}
	}
	if cache.JsonContent != nil {
		clone.JsonContent = make(map[string]interface{}, len(cache.JsonContent))
		for k, v := range cache.JsonContent {
			clone.JsonContent[k] = v
		}
	}
	return clone
}

func GetUA(uaType string) string {
	switch uaType {
	case "mobile":
		return fmt.Sprintf("Mozilla/5.0 (Linux; %s; %s Build/OPM1.171019.019; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/71.0.3578.99 Mobile Safari/537.36 (schild:%s) (device:%s) Language/zh_CN com.chaoxing.mobile/ChaoXingStudy_3_%s_android_phone_%s (@Kalimdor)_%s",
			ANDROID_VERSION, DEVICE_VENDOR, MobileUASign(DEVICE_VENDOR, "zh_CN", APP_VERSION, BUILD, IMEI), DEVICE_VENDOR, APP_VERSION, BUILD, IMEI)
	case "iphone":
		return "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1"
	case "web":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/107.0.0.0 Safari/537.36 Edg/107.0.1418.35"
	default:
		return ""
	}
}

func MobileUASign(model, locale, version, build, imei string) string {
	str := fmt.Sprintf("(schild:ipL$TkeiEmfy1gTXb2XHrdLN0a@7c^vu) (device:%s) Language/%s com.chaoxing.mobile/ChaoXingStudy_3_%s_android_phone_%s (@Kalimdor)_%s", model, locale, version, build, imei)
	return fmt.Sprintf("%x", md5.Sum([]byte(str)))
}

func aesEncryptBase64(block cipher.Block, iv []byte, plain string) string {
	padLen := block.BlockSize() - len(plain)%block.BlockSize()
	padded := append([]byte(plain), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out)
}

func (cache *Session) Login(retry int) (string, error) {
	return cache.LoginContext(context.Background(), retry)
}

func (cache *Session) LoginContext(ctx context.Context, retry int) (string, error) {
	ctx = ensureCtx(ctx)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key := []byte(KEY)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	form := url.Values{
		"fid": {"-1"}, "uname": {aesEncryptBase64(block, key, cache.Name)}, "password": {aesEncryptBase64(block, key, cache.Password)},
		"refer": {"http%3A%2F%2Fi.mooc.chaoxing.com"}, "t": {"true"}, "forbidotherlogin": {"0"},
		"validate": {""}, "doubleFactorLogin": {"0"}, "independentId": {"0"}, "independentNameId": {"0"},
	}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://passport2.chaoxing.com/fanyalogin", strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := cache.requestClient().Do(req)
		if err != nil {
			return "", err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return "", fmt.Errorf("读取学习通登录响应失败: %w", err)
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			return "", &RemoteError{Operation: "学习通登录", StatusCode: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), BodySummary: responseSummary(body)}
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return "", errors.New("学习通登录响应为空")
		}
		if strings.Contains(string(body), "很抱歉，您所浏览的页面暂时不能访问！") {
			if waitErr := waitForRetry(ctx, time.Duration(retry*5)*time.Second); waitErr != nil {
				return "", waitErr
			}
			retry--
			continue
		}
		utils.CookiesAddNoRepetition(&cache.cookies, resp.Cookies())
		return string(body), nil
	}
}
