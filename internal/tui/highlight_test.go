package tui

import (
	"path/filepath"
	"strings"
	"testing"

	accountpkg "github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/model"
)

func TestHighlightJSONRedactsSecrets(t *testing.T) {
	raw := `{"Account":"18800000000","Password":"plain-password","WorkerCount":4,"TaskKind":"task_points"}`
	out := highlightJSON(raw, 80)
	if strings.Contains(out, "plain-password") {
		t.Fatalf("JSON highlighter leaked password:\n%s", out)
	}
	for _, want := range []string{"18800000000", "********", "WorkerCount", "task_points"} {
		if !strings.Contains(out, want) {
			t.Fatalf("JSON highlighter missing %q:\n%s", want, out)
		}
	}
}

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

func TestSQLiteSettingsPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "settings.db")
	s := testClient(t, dbPath)
	m := newAppModel(t.Context(), s)
	m.width, m.height = 120, 34
	m.resizeComponents()

	pressKey(m, "tab")
	pressKey(m, "tab")
	pressKey(m, "tab")
	if m.activeTab != tabSettings {
		t.Fatalf("expected tabSettings, got %v", m.activeTab)
	}

	before := s.configStore.Current().Task.EffectiveWorkerCount()
	pressKey(m, "right")
	after := s.configStore.Current().Task.EffectiveWorkerCount()
	if after != before+1 {
		t.Fatalf("worker count = %d, want %d", after, before+1)
	}

	s2 := testClient(t, dbPath)
	if err := s2.loadSQLiteSettings(); err != nil {
		t.Fatal(err)
	}
	if got := s2.configStore.Current().Task.EffectiveWorkerCount(); got != after {
		t.Fatalf("reloaded worker count = %d, want %d", got, after)
	}
}

func TestTaskInspectorAndInitialLoginView(t *testing.T) {
	s := testClient(t, filepath.Join(t.TempDir(), "nav.db"))
	emptyModel := newAppModel(t.Context(), s)
	emptyModel.width, emptyModel.height = 120, 34
	emptyView := emptyModel.View()
	for _, want := range []string{"扫码登录", "账密登录", "短信登录", "未登录"} {
		if !strings.Contains(emptyView, want) {
			t.Fatalf("initial empty view missing %q:\n%s", want, emptyView)
		}
	}

	password := "secret-pass"
	acc, err := s.accountService.EnsureLearningAccountWithSession(accountpkg.EnsureLearningAccountInput{
		LoginAccount: "18800000000",
		Password:     &password,
		Name:         "导航测试用户",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Create(&model.TaskPO{
		ID:                 "task-nav-1",
		AccountID:          acc.ID,
		Status:             model.TaskStatusRunning,
		TaskKind:           "task_points",
		ConfigSnapshotJSON: `{"Account":"18800000000","Password":"secret-pass","WorkerCount":3}`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	m := newAppModel(t.Context(), s)
	m.width, m.height = 120, 34
	m.resizeComponents()

	topView := m.View()
	if !strings.Contains(topView, "已登录 导航测试用户 18800000000") {
		t.Fatalf("top right missing login status, name and phone:\n%s", topView)
	}

	pressKey(m, "3")
	pressKey(m, "right")
	if !m.taskFocusLogs {
		t.Fatal("expected right arrow to focus task inspector")
	}
	pressKey(m, "v")
	if !m.taskInspectJSON {
		t.Fatal("expected v to switch inspector to JSON snapshot")
	}
	view := m.View()
	if strings.Contains(view, "secret-pass") {
		t.Fatalf("password leaked in JSON snapshot view:\n%s", view)
	}
	if !strings.Contains(view, "WorkerCount") {
		t.Fatalf("expected JSON snapshot content in view:\n%s", view)
	}
}
