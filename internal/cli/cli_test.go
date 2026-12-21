package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestHelpDoesNotOpenDatabase(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if err := Run(context.Background(), []string{"help"}, strings.NewReader(""), &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "account list") || !strings.Contains(out.String(), "run") {
		t.Fatalf("help=%q", out.String())
	}
}

func TestRunRequiresCourse(t *testing.T) {
	_, err := runCommand(context.Background(), nil, []string{"--account", "a", "--kind", "works"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "course") {
		t.Fatalf("err=%v", err)
	}
}
