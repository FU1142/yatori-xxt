package tui

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestHighlightLogLines(t *testing.T) {
	lines := []string{
		"2026-12-20 22:55:00 [视频] 开始学习 progress=3/10 30%",
		"2026-12-20 22:55:05 [DONE] 章节完成 100%",
		"2026-12-20 22:55:10 [WARN] 网络重试 token=secret-val",
	}
	out := highlightLogLines(lines, 72)
	if strings.Contains(out, "secret-val") {
		t.Fatalf("log highlighter leaked token:\n%s", out)
	}
	for _, want := range []string{"[视频]", "3/10", "章节完成", "网络重试"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log highlighter missing %q:\n%s", want, out)
		}
	}
}

func TestCompactQRRenderSize(t *testing.T) {
	url := "https://passport2.chaoxing.com/toauthlogin?uuid=1234567890abcdef1234567890abcdef&enc=abcdef1234567890abcdef1234567890"
	qr, err := renderCompactQR(url)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(qr, "\n")
	if len(lines) == 0 || len(lines) > defaultQRBoxH {
		t.Fatalf("compact QR too tall: %d lines (max %d)", len(lines), defaultQRBoxH)
	}
	s := testClient(t, filepath.Join(t.TempDir(), "qr.db"))
	m := newAppModel(t.Context(), s)
	m.width, m.height = 120, 30
	m.cancelQR()
	if strings.Contains(m.renderLoginCard(), "二维码暂不可用") {
		t.Fatal("canceled QR rendered as unavailable")
	}
	m.qrLoading = true
	loadingCard := m.renderLoginCard()
	loadingLines := strings.Split(loadingCard, "\n")

	m.qrLoading = false
	m.qrASCII = qr
	card := m.renderLoginCard()
	cardLines := strings.Split(card, "\n")
	if len(loadingLines) != len(cardLines) {
		t.Fatalf("login card height jumped after QR load: loading=%d, loaded=%d", len(loadingLines), len(cardLines))
	}
	if len(cardLines) > m.contentHeight() {
		t.Fatalf("login card overflowed 30-row window: card=%d lines, contentHeight=%d", len(cardLines), m.contentHeight())
	}
	if !strings.Contains(card, "账密登录") || !strings.Contains(card, "短信登录") {
		t.Fatalf("login card missing right-side form:\n%s", card)
	}
	m.height = 24
	smallCard := m.renderLoginCard()
	if len(strings.Split(smallCard, "\n")) > m.contentHeight() {
		t.Fatalf("login card overflowed 24-row window")
	}
	if strings.Contains(smallCard, "窗口高度不足") || strings.Contains(smallCard, "扫码登录") {
		t.Fatalf("small window should hide QR cleanly without nag text:\n%s", smallCard)
	}
}
