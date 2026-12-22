package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"
)

func TestInputKeepsCursorHidden(t *testing.T) {
	for _, secret := range []bool{false, true} {
		in := newInput("请输入", 32, 20, secret)
		for range 2 {
			in.Focus()
			if !in.Focused() || in.Cursor.Mode() != cursor.CursorHide || !in.Cursor.Blink {
				t.Fatal("focused input shows a cursor")
			}
			var cmd tea.Cmd
			in, cmd = in.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("abc")})
			if in.Value() == "" {
				t.Fatal("hidden cursor prevents typing")
			}
			if cmd != nil {
				t.Fatal("typing starts a cursor blink command")
			}
			in.SetCursor(1)
			visible := renderInputView(in, "", true, 20)
			blurred := in
			blurred.Blur()
			if visible != renderInputView(blurred, "", true, 20) {
				t.Fatal("focused rendering contains a visible cursor")
			}
			if secret && strings.Contains(visible, "abc") {
				t.Fatal("password is visible")
			}
			in.Blur()
		}
	}
}
