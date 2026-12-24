package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxt"
)

func TestSMSSendKeepsQRAndEnforcesCooldown(t *testing.T) {
	c := testClient(t, filepath.Join(t.TempDir(), "local.db"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := newAppModel(ctx, c)
	m.modal = modalLogin
	m.prepareLoginInputs(loginSMS)
	m.loginGen = 1
	m.qrASCII = "qr"
	m.qrSession = &xxt.QRLogin{}
	qrCanceled := false
	m.qrCancel = func() { qrCanceled = true }
	m.loginPhoneIn.SetValue("18800000000")

	if _, cmd := m.Update(keyMsg("enter")); cmd == nil {
		t.Fatal("sending SMS did not return a command")
	}
	if qrCanceled || m.qrSession == nil || m.qrASCII != "qr" {
		t.Fatal("sending SMS closed the QR session")
	}

	m.Update(smsSentMsg{gen: m.loginGen, session: &xxt.SMSLogin{}, phone: "18800000000"})
	if remaining := m.smsCooldownRemaining("18800000000"); remaining < 59 || remaining > 60 {
		t.Fatalf("cooldown = %d seconds", remaining)
	}
	m.Update(keyMsg("up"))
	if _, cmd := m.Update(keyMsg("enter")); cmd != nil {
		t.Fatal("cooldown allowed a second SMS command")
	}
	if !strings.Contains(m.loginError, "秒后可重发") {
		t.Fatalf("cooldown error = %q", m.loginError)
	}

	m.smsCooldownUntil = time.Now().Add(-time.Second)
	m.loginError = ""
	if _, cmd := m.Update(keyMsg("enter")); cmd == nil {
		t.Fatal("expired cooldown did not allow SMS command")
	}
	if qrCanceled || m.qrSession == nil || m.qrASCII != "qr" {
		t.Fatal("resending SMS closed the QR session")
	}
}
