package xxt

import (
	"context"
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
	"golang.org/x/net/html"
)

const maxQRResponseBytes = 2 << 20

var (
	qrLoginPageEndpoint = "https://passport2.chaoxing.com/login"
	qrCreateEndpoint    = "https://passport2.chaoxing.com/createqr"
	qrStatusEndpoint    = "https://passport2.chaoxing.com/getauthstatus"
	qrContentEndpoint   = "https://passport2.chaoxing.com/toauthlogin"
)

type QRStatus struct {
	Status      string
	ScannedName string
}

type QRLogin struct {
	uuid       string
	enc        string
	content    string
	client     *http.Client
	jar        http.CookieJar
	lastPolled time.Time
	lastStatus QRStatus
	cookies    []*http.Cookie
}

func NewQRLogin(ctx context.Context) (*QRLogin, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	login := &QRLogin{jar: jar}
	login.client = &http.Client{
		Jar:     jar,
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if req.Response != nil && req.Response.Request != nil {
				login.captureCookies(req.Response.Request.URL, req.Response.Cookies())
			}
			return nil
		},
	}
	if err := login.initialize(ctx); err != nil {
		return nil, err
	}
	return login, nil
}

func (q *QRLogin) Content() string { return q.content }

func (q *QRLogin) Poll(ctx context.Context) (QRStatus, error) {
	if q == nil || q.client == nil || q.uuid == "" || q.enc == "" {
		return QRStatus{}, errors.New("学习通扫码会话无效")
	}
	if !q.lastPolled.IsZero() && time.Since(q.lastPolled) < time.Second {
		return q.lastStatus, nil
	}
	form := url.Values{"enc": {q.enc}, "uuid": {q.uuid}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrStatusEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return QRStatus{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))
	body, err := q.do(req)
	if err != nil {
		return QRStatus{}, err
	}
	var parsed struct {
		Status   bool   `json:"status"`
		Type     any    `json:"type"`
		Nickname string `json:"nickname"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		logProtocolFailure("qr.poll.decode", qrStatusEndpoint, http.StatusOK, body, err)
		return QRStatus{}, ErrRemoteBusy
	}
	status := QRStatus{Status: "pending"}
	if parsed.Status {
		status.Status = "confirmed"
	} else {
		switch anyString(parsed.Type) {
		case "1":
			status.Status = "failed"
		case "2":
			status.Status = "expired"
		case "4":
			status.Status = "scanned"
			status.ScannedName = strings.TrimSpace(parsed.Nickname)
		}
	}
	q.lastPolled = time.Now()
	q.lastStatus = status
	return status, nil
}

func (q *QRLogin) Cache() *xxtapi.Session {
	cache := &xxtapi.Session{}
	cookies := cloneHTTPCookies(q.cookies)
	cache.SetCookies(cookies)
	return cache
}

func (q *QRLogin) initialize(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, qrLoginPageEndpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))
	body, err := q.do(req)
	if err != nil {
		return err
	}
	q.uuid, q.enc, err = parseQRKeys(body)
	if err != nil {
		logProtocolFailure("qr.initialize.keys", qrLoginPageEndpoint, http.StatusOK, body, err)
		return err
	}
	createURL, err := url.Parse(qrCreateEndpoint)
	if err != nil {
		return err
	}
	values := createURL.Query()
	values.Set("uuid", q.uuid)
	values.Set("fid", "-1")
	createURL.RawQuery = values.Encode()
	createReq, err := http.NewRequestWithContext(ctx, http.MethodGet, createURL.String(), nil)
	if err != nil {
		return err
	}
	createReq.Header.Set("User-Agent", xxtapi.GetUA("web"))
	if _, err := q.do(createReq); err != nil {
		return err
	}
	contentURL, err := url.Parse(qrContentEndpoint)
	if err != nil {
		return err
	}
	values = contentURL.Query()
	values.Set("uuid", q.uuid)
	values.Set("enc", q.enc)
	contentURL.RawQuery = values.Encode()
	q.content = contentURL.String()
	return nil
}

func (q *QRLogin) do(req *http.Request) ([]byte, error) {
	resp, err := q.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		logUpstreamFailure(req.Context(), req, nil, nil, nil, err)
		if normalized := normalizeLoginError(err); errors.Is(normalized, ErrRemoteTimeout) {
			return nil, ErrRemoteTimeout
		}
		return nil, ErrRemoteBusy
	}
	var requestBody []byte
	if req.GetBody != nil {
		if body, bodyErr := req.GetBody(); bodyErr == nil {
			var readErr error
			requestBody, readErr = io.ReadAll(body)
			if readErr != nil {
				log.Printf("xxt_request_body_capture_failed target=%s error=%v request_body=%s", req.URL.String(), readErr, requestBody)
			}
			if closeErr := body.Close(); closeErr != nil {
				log.Printf("xxt_request_body_close_failed target=%s error=%v", req.URL.String(), closeErr)
			}
		} else {
			log.Printf("xxt_request_body_capture_failed target=%s error=%v", req.URL.String(), bodyErr)
		}
	}
	captureFailureBody(req.Context(), req, resp, requestBody)
	defer resp.Body.Close()
	q.captureCookies(resp.Request.URL, resp.Cookies())
	if resp.StatusCode >= 500 {
		return nil, ErrRemoteBusy
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("学习通扫码接口状态码异常: %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxQRResponseBytes+1))
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		logProtocolFailure("qr.read", req.URL.String(), resp.StatusCode, body, err)
		return nil, err
	}
	if len(body) > maxQRResponseBytes {
		logProtocolFailure("qr.response_size", req.URL.String(), resp.StatusCode, body, errors.New("学习通扫码响应过大"))
		return nil, errors.New("学习通扫码响应过大")
	}
	return body, nil
}

func (q *QRLogin) captureCookies(source *url.URL, cookies []*http.Cookie) {
	for _, cookie := range cookies {
		q.cookies = mergePreservedCookie(q.cookies, source, cookie)
	}
}

func mergePreservedCookie(cookies []*http.Cookie, source *url.URL, cookie *http.Cookie) []*http.Cookie {
	if cookie == nil || source == nil || strings.TrimSpace(cookie.Name) == "" {
		return cookies
	}
	clone := *cookie
	if clone.Domain == "" {
		clone.Domain = source.Hostname()
	}
	if clone.Path == "" {
		clone.Path = defaultCookiePath(source.Path)
	}
	key := clone.Name + "\x00" + strings.ToLower(clone.Domain) + "\x00" + clone.Path
	for index, existing := range cookies {
		if existing == nil {
			continue
		}
		existingKey := existing.Name + "\x00" + strings.ToLower(existing.Domain) + "\x00" + existing.Path
		if existingKey != key {
			continue
		}
		if clone.MaxAge < 0 || (!clone.Expires.IsZero() && clone.Expires.Before(time.Now())) {
			return append(cookies[:index], cookies[index+1:]...)
		}
		cookies[index] = &clone
		return cookies
	}
	if clone.MaxAge >= 0 {
		cookies = append(cookies, &clone)
	}
	return cookies
}

func defaultCookiePath(requestPath string) string {
	if requestPath == "" || requestPath[0] != '/' || requestPath == "/" {
		return "/"
	}
	lastSlash := strings.LastIndex(requestPath, "/")
	if lastSlash <= 0 {
		return "/"
	}
	return requestPath[:lastSlash]
}

func cloneHTTPCookies(cookies []*http.Cookie) []*http.Cookie {
	cloned := make([]*http.Cookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil {
			continue
		}
		copy := *cookie
		cloned = append(cloned, &copy)
	}
	return cloned
}

func parseQRKeys(body []byte) (string, string, error) {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", "", err
	}
	values := map[string]string{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "input" {
			id, value := "", ""
			for _, attr := range node.Attr {
				switch attr.Key {
				case "id":
					id = attr.Val
				case "value":
					value = attr.Val
				}
			}
			if id == "uuid" || id == "enc" {
				values[id] = strings.TrimSpace(value)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if values["uuid"] == "" || values["enc"] == "" {
		return "", "", ErrRemoteBusy
	}
	return values["uuid"], values["enc"], nil
}
