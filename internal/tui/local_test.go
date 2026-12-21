package tui

import (
	"bytes"
	"strings"
	"testing"
)

func TestQuickExit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("YATORI_CONFIG", "file-must-not-be-read.toml")
	for i := 0; i < 3; i++ {
		var output, diagnostics bytes.Buffer
		if err := Run(t.Context(), strings.NewReader("q"), &output, &diagnostics); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "Yatori") || strings.Contains(diagnostics.String(), "database is closed") {
			t.Fatalf("menu: %s, diagnostics: %s", output.String(), diagnostics.String())
		}
	}
}
