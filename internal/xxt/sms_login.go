package xxt

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var (
	ErrInvalidSMSCode      = errors.New("短信验证码错误")
	ErrSMSCodeRejected     = errors.New("学习通拒绝发送短信验证码")
	ErrSMSLoginRejected    = errors.New("学习通拒绝短信验证码登录")
	ErrSMSLoginUnsupported = errors.New("该学习通账号需要在学习通完成额外确认")
	ErrSMSProtocol         = errors.New("学习通短信登录响应异常")
)

const (
	smsCodeURL               = "https://passport2-api.chaoxing.com/api/sendcaptcha"
	smsLoginURL              = "https://passport2-api.chaoxing.com/v11/loginregister?cx_xxt_passport=json"
	smsCountryCode           = "86"
	smsCodeSignKey           = "jsDyctOCnay7uotq"
	smsLoginEncryptKey       = "z4ok6lu^oWp4_AES"
	maxSMSLoginResponseBytes = 1 << 20
)

var (
	smsCodeEndpoint       = smsCodeURL
	smsLoginEndpoint      = smsLoginURL
	smsNow                = time.Now
	newSMSLoginHTTPClient = defaultSMSLoginHTTPClient
)

type SMSLogin struct {
	client  *http.Client
	cookies []*http.Cookie
}

type smsPassportResult struct {
	Status    *bool  `json:"status"`
	Message   string `json:"mes"`
	Type      int    `json:"type"`
	URL       string `json:"url"`
	WebURL    string `json:"webUrl"`
	BindURL   string `json:"bindUrl"`
	IgnoreURL string `json:"ignoreUrl"`
}

type smsFinalLoginResult struct {
	Result    int             `json:"result"`
	ErrorCode int             `json:"errorCode"`
	ErrorMsg  string          `json:"errorMsg"`
	Message   json.RawMessage `json:"msg"`
}

func NewSMSLogin() (*SMSLogin, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	login := &SMSLogin{}
	login.client = newSMSLoginHTTPClient(jar, func(req *http.Request, _ []*http.Request) error {
		if req.Response != nil && req.Response.Request != nil {
			login.captureCookies(req.Response.Request.URL, req.Response.Cookies())
		}
		if !isAllowedSMSURL(req.URL) {
			return errors.New("学习通短信登录跳转地址无效")
		}
		return nil
	})
	if login.client == nil {
		return nil, errors.New("学习通短信登录客户端为空")
	}
	login.client.Jar = jar
	return login, nil
}

func (s *SMSLogin) SendCode(ctx context.Context, phone string) error {
	if s == nil || s.client == nil {
		return errors.New("学习通短信登录会话无效")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timestamp := smsNow().UnixMilli()
	form := url.Values{
		"to":          {phone},
		"countrycode": {smsCountryCode},
		"time":        {fmt.Sprintf("%d", timestamp)},
		"enc":         {smsCodeSignature(phone, timestamp)},
	}
	body, statusCode, err := s.postForm(ctx, smsCodeEndpoint, form)
	if err != nil {
		return err
	}
	var result struct {
		Status  *bool  `json:"status"`
		Message string `json:"mes"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Status == nil {
		logProtocolFailure("sms.send_code.decode", smsCodeEndpoint, statusCode, body, err)
		return ErrSMSProtocol
	}
	if *result.Status {
		return nil
	}
	if isSMSRiskMessage(result.Message) {
		logSMSRejection("send_code", statusCode, smsRejectionCategory(result.Message), body)
		return ErrRiskControl
	}
	logSMSRejection("send_code", statusCode, smsRejectionCategory(result.Message), body)
	return ErrSMSCodeRejected
}

func (s *SMSLogin) Login(ctx context.Context, phone, code string) (*xxtapi.Session, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("学习通短信登录会话无效")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	loginInfo, err := encryptSMSLoginInfo(phone, code)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"logininfo":   {loginInfo},
		"countrycode": {smsCountryCode},
		"loginType":   {"2"},
		"roleSelect":  {"true"},
		"entype":      {"1"},
	}
	body, statusCode, err := s.postForm(ctx, smsLoginEndpoint, form)
	if err != nil {
		return nil, err
	}
	var result smsPassportResult
	if err := json.Unmarshal(body, &result); err != nil || result.Status == nil {
		logProtocolFailure("sms.passport.decode", smsLoginEndpoint, statusCode, body, err)
		return nil, ErrSMSProtocol
	}
	if !*result.Status {
		logSMSRejection("passport", statusCode, smsRejectionCategory(result.Message), body)
		return nil, classifySMSLoginRejection(result.Message)
	}
	switch result.Type {
	case 1:
		return s.completeLogin(ctx, result.URL)
	case 2, 3:
		logProtocolFailure("sms.passport.unsupported", smsLoginEndpoint, statusCode, body, ErrSMSLoginUnsupported)
		return nil, ErrSMSLoginUnsupported
	default:
		logProtocolFailure("sms.passport.type", smsLoginEndpoint, statusCode, body, ErrSMSProtocol)
		return nil, ErrSMSProtocol
	}
}

func (s *SMSLogin) completeLogin(ctx context.Context, target string) (*xxtapi.Session, error) {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil || !isAllowedSMSURL(parsed) {
		logProtocolFailure("sms.complete.url", target, 0, nil, ErrSMSProtocol)
		return nil, ErrSMSProtocol
	}
	body, statusCode, err := s.postForm(ctx, parsed.String(), url.Values{})
	if err != nil {
		return nil, err
	}
	var result smsFinalLoginResult
	if err := json.Unmarshal(body, &result); err != nil {
		logProtocolFailure("sms.complete.decode", target, statusCode, body, err)
		return nil, ErrSMSProtocol
	}
	if result.Result != 1 {
		logSMSRejection("complete", statusCode, smsRejectionCategory(result.ErrorMsg), body)
		if result.ErrorCode == -5 {
			return nil, ErrSMSLoginUnsupported
		}
		return nil, classifySMSLoginRejection(result.ErrorMsg)
	}
	if len(bytes.TrimSpace(result.Message)) == 0 || bytes.Equal(bytes.TrimSpace(result.Message), []byte("null")) {
		logProtocolFailure("sms.complete.missing_message", target, statusCode, body, ErrSMSProtocol)
		return nil, ErrSMSProtocol
	}
	cache := &xxtapi.Session{}
	cache.SetCookies(cloneHTTPCookies(s.cookies))
	return cache, nil
}

func (s *SMSLogin) postForm(ctx context.Context, target string, form url.Values) ([]byte, int, error) {
	requestBody := []byte(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(string(requestBody)))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))
	resp, err := s.client.Do(req)
	if err != nil {
		logUpstreamFailure(ctx, req, nil, requestBody, nil, err)
		return nil, 0, normalizeSMSLoginError(ctx, err)
	}
	captureFailureBody(ctx, req, resp, requestBody)
	defer resp.Body.Close()
	s.captureCookies(resp.Request.URL, resp.Cookies())
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusGatewayTimeout {
		return nil, resp.StatusCode, ErrRemoteTimeout
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, resp.StatusCode, ErrRiskControl
	}
	if resp.StatusCode >= 500 {
		return nil, resp.StatusCode, ErrRemoteBusy
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, ErrRemoteBusy
	}
	body, err := readLimitedSMSLoginBody(resp.Body)
	if err != nil {
		logProtocolFailure("sms.read", target, resp.StatusCode, body, err)
		return nil, resp.StatusCode, normalizeSMSLoginError(ctx, err)
	}
	return body, resp.StatusCode, nil
}

func (s *SMSLogin) captureCookies(source *url.URL, cookies []*http.Cookie) {
	for _, cookie := range cookies {
		s.cookies = mergePreservedCookie(s.cookies, source, cookie)
	}
}

func defaultSMSLoginHTTPClient(jar http.CookieJar, redirect func(*http.Request, []*http.Request) error) *http.Client {
	return &http.Client{
		Transport:     http.DefaultTransport.(*http.Transport).Clone(),
		Jar:           jar,
		Timeout:       15 * time.Second,
		CheckRedirect: redirect,
	}
}

func smsCodeSignature(phone string, timestamp int64) string {
	sum := md5.Sum([]byte(phone + smsCodeSignKey + fmt.Sprintf("%d", timestamp)))
	return hex.EncodeToString(sum[:])
}

func encryptSMSLoginInfo(phone, code string) (string, error) {
	payload, err := json.Marshal(struct {
		Username string `json:"uname"`
		Code     string `json:"code"`
	}{Username: phone, Code: code})
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher([]byte(smsLoginEncryptKey))
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(payload, block.BlockSize())
	encrypted := make([]byte, len(padded))
	for start := 0; start < len(padded); start += block.BlockSize() {
		block.Encrypt(encrypted[start:start+block.BlockSize()], padded[start:start+block.BlockSize()])
	}
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func readLimitedSMSLoginBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxSMSLoginResponseBytes+1))
	if err != nil {
		return data, err
	}
	if len(data) > maxSMSLoginResponseBytes {
		return data, ErrSMSProtocol
	}
	return data, nil
}

func normalizeSMSLoginError(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return ErrRemoteTimeout
	}
	if errors.Is(err, ErrSMSProtocol) {
		return ErrSMSProtocol
	}
	return ErrRemoteBusy
}

func classifySMSLoginRejection(message string) error {
	message = strings.TrimSpace(message)
	if isSMSRiskMessage(message) {
		return ErrRiskControl
	}
	if strings.Contains(message, "验证码") || strings.Contains(message, "动态码") {
		return ErrInvalidSMSCode
	}
	return ErrSMSLoginRejected
}

func isSMSRiskMessage(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	return strings.Contains(message, "风控") ||
		strings.Contains(message, "频繁") ||
		strings.Contains(message, "锁定") ||
		strings.Contains(message, "locked_ip") ||
		strings.Contains(message, "暂时不能访问")
}

func smsRejectionCategory(message string) string {
	message = strings.ToLower(strings.TrimSpace(message))
	switch {
	case isSMSRiskMessage(message):
		return "risk_control"
	case strings.Contains(message, "验证码") || strings.Contains(message, "动态码"):
		return "invalid_code"
	case strings.Contains(message, "手机号") || strings.Contains(message, "手机号码"):
		if strings.Contains(message, "注册") || strings.Contains(message, "绑定") || strings.Contains(message, "存在") {
			return "phone_account_state"
		}
		return "invalid_phone"
	case strings.Contains(message, "图形") || strings.Contains(message, "captcha"):
		return "captcha_required"
	default:
		return "business_rejected"
	}
}

func logSMSRejection(stage string, statusCode int, category string, body []byte) {
	log.Printf("学习通短信登录业务拒绝 stage=%s upstream_status=%d category=%s response_body=%s", stage, statusCode, category, body)
}

func isAllowedSMSURL(candidate *url.URL) bool {
	if candidate == nil || candidate.Hostname() == "" {
		return false
	}
	host := strings.ToLower(candidate.Hostname())
	if candidate.Scheme == "https" && (host == "chaoxing.com" || strings.HasSuffix(host, ".chaoxing.com")) {
		return true
	}
	for _, endpoint := range []string{smsCodeEndpoint, smsLoginEndpoint} {
		parsed, err := url.Parse(endpoint)
		if err == nil && parsed.Scheme == "http" && candidate.Scheme == "http" && parsed.Host == candidate.Host {
			return true
		}
	}
	return false
}
