package api

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestXueXiTongTransportVerifiesTLSCertificates(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	untrusted := &http.Client{Transport: newSharedTransport()}
	defer untrusted.CloseIdleConnections()
	response, err := untrusted.Get(server.URL)
	if response != nil {
		response.Body.Close()
	}
	if err == nil {
		t.Fatal("transport accepted a self-signed TLS certificate")
	}

	trustedTransport := newSharedTransport()
	trustedTransport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	trusted := &http.Client{Transport: trustedTransport}
	defer trusted.CloseIdleConnections()
	response, err = trusted.Get(server.URL)
	if err != nil {
		t.Fatalf("transport rejected an explicitly trusted TLS certificate: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}
}

func TestPullSliderImgApiDoesNotForwardCookies(t *testing.T) {
	pngBody := newTestPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Cookie"); got != "" {
			t.Errorf("滑块图片请求转发了 Cookie: %q", got)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBody)
	}))
	defer server.Close()

	cache := &Session{}
	cache.SetCookies([]*http.Cookie{{Name: "session", Value: "sensitive"}})
	if _, err := cache.FetchSliderImageForChallengeContext(context.Background(), server.URL, ""); err != nil {
		t.Fatalf("拉取未重定向的图片失败: %v", err)
	}
}

func TestPullSliderImgApiRejectsRedirects(t *testing.T) {
	redirectTargetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirectTargetHits++
	}))
	defer target.Close()

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()

	if _, err := (&Session{}).FetchSliderImageForChallengeContext(context.Background(), source.URL, ""); err == nil {
		t.Fatal("滑块图片请求接受了重定向")
	}
	if redirectTargetHits != 0 {
		t.Fatalf("滑块图片请求跟随了重定向，目标收到 %d 次请求", redirectTargetHits)
	}
}

func newTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.White)
	var body bytes.Buffer
	if err := png.Encode(&body, img); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}
