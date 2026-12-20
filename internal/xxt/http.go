package xxt

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"time"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func logAuthProtocolFailure(_ context.Context, stage, target string, status int, body []byte, err error) {
	logProtocolFailure(stage, target, status, body, err)
}

func NewHTTPClient(_ *xxtapi.Session) *http.Client {
	return &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), Timeout: 20 * time.Second}
}

func DoWithHeaders(ctx context.Context, client *http.Client, cache *xxtapi.Session, method, target string, body io.Reader, headers http.Header) (*http.Response, error) {
	if client == nil {
		client = NewHTTPClient(cache)
	}
	var requestBody []byte
	var err error
	if body != nil {
		requestBody, err = io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(requestBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", xxtapi.GetUA("web"))
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	for _, cookie := range cacheCookies(cache) {
		req.AddCookie(cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		logUpstreamFailure(ctx, req, nil, requestBody, nil, err)
		return nil, err
	}
	captureFailureBody(ctx, req, resp, requestBody)
	mergeResponseCookies(cache, resp.Cookies())
	return resp, nil
}

type replayBody struct {
	data []byte
	err  error
	done bool
}

func (b *replayBody) Read(p []byte) (int, error) {
	if len(b.data) > 0 {
		n := copy(p, b.data)
		b.data = b.data[n:]
		if len(b.data) == 0 && b.err != nil {
			err := b.err
			b.err = nil
			return n, err
		}
		return n, nil
	}
	if b.err != nil {
		err := b.err
		b.err = nil
		return 0, err
	}
	if b.done {
		return 0, io.EOF
	}
	b.done = true
	return 0, io.EOF
}

func (b *replayBody) Close() error { return nil }

func logUpstreamFailure(_ context.Context, req *http.Request, resp *http.Response, requestBody []byte, responseBody []byte, err error) {
	if req == nil {
		return
	}
	status := 0
	headers := http.Header{}
	if resp != nil {
		status = resp.StatusCode
		headers = resp.Header.Clone()
	}
	log.Printf("xxt_upstream_failed target=%s method=%s status=%d error=%v request_headers=%v request_body=%s response_headers=%v response_body=%s", req.URL.String(), req.Method, status, err, req.Header.Clone(), requestBody, headers, responseBody)
}

func captureFailureBody(ctx context.Context, req *http.Request, resp *http.Response, requestBody []byte) {
	if req == nil || resp == nil || resp.StatusCode < http.StatusBadRequest {
		return
	}
	body, err := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); closeErr != nil {
		log.Printf("xxt_response_close_failed target=%s status=%d error=%v", req.URL.String(), resp.StatusCode, closeErr)
	}
	resp.Body = &replayBody{data: body, err: err}
	logUpstreamFailure(ctx, req, resp, requestBody, body, err)
}

func logProtocolFailure(stage, target string, status int, body []byte, err error) {
	log.Printf("xxt_protocol_failed stage=%s target=%s upstream_status=%d error=%v response_body=%s", stage, target, status, err, body)
}

func cacheCookies(cache *xxtapi.Session) []*http.Cookie {
	if cache == nil {
		return nil
	}
	return cache.GetCookies()
}

func mergeResponseCookies(cache *xxtapi.Session, incoming []*http.Cookie) {
	if cache == nil || len(incoming) == 0 {
		return
	}
	merged := append([]*http.Cookie(nil), cache.GetCookies()...)
	for _, cookie := range incoming {
		if cookie == nil {
			continue
		}
		replaced := false
		for index, current := range merged {
			if current != nil && current.Name == cookie.Name {
				merged[index] = cookie
				replaced = true
				break
			}
		}
		if !replaced {
			merged = append(merged, cookie)
		}
	}
	cache.SetCookies(merged)
}
