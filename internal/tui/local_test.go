package tui

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

type loggingInput struct {
	*strings.Reader
}

func (r loggingInput) Read(p []byte) (int, error) {
	log.Printf("章节状态请求失败: %v", context.Canceled)
	return r.Reader.Read(p)
}

func TestQuickExit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("YATORI_CONFIG", "file-must-not-be-read.toml")
	defer log.SetOutput(log.Writer())
	for i := 0; i < 3; i++ {
		var output, diagnostics bytes.Buffer
		log.SetOutput(&diagnostics)
		if err := Run(t.Context(), loggingInput{strings.NewReader("q")}, &output); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "Yatori") || diagnostics.Len() != 0 || log.Writer() != &diagnostics {
			t.Fatalf("menu: %s, diagnostics: %s", output.String(), diagnostics.String())
		}
	}
}
