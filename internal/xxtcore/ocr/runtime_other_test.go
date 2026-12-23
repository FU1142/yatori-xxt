//go:build !cgo || (!linux && !windows && !darwin) || (linux && !amd64) || (windows && !amd64)

package ocr

import (
	"context"
	"errors"
	"image"
	"runtime"
	"strings"
	"testing"
)

func TestUnavailableRuntimeReportsPlatform(t *testing.T) {
	for _, err := range []error{Init(), func() error {
		_, err := RecognizeContext(context.Background(), image.NewGray(image.Rect(0, 0, 10, 10)))
		return err
	}()} {
		var diagnosticErr *DiagnosticError
		if !errors.As(err, &diagnosticErr) || !strings.Contains(err.Error(), runtime.GOOS+"/"+runtime.GOARCH) || !strings.Contains(err.Error(), "CGO") {
			t.Fatalf("runtime availability error = %v", err)
		}
	}
}
