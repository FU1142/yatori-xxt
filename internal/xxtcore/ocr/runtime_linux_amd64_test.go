//go:build linux && amd64 && cgo

package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"os"
	"sync"
	"testing"
)

func TestCxKittyReferenceRecognition(t *testing.T) {
	raw, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct{ Cases []struct{ Name, Text string } }
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	for _, tc := range reference.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			text, err := RecognizeContext(context.Background(), readReferenceImage(t, tc.Name))
			if err != nil || text != tc.Text {
				t.Fatalf("text=%q want=%q err=%v", text, tc.Text, err)
			}
		})
	}
}

func TestWriteRuntimeUsesUniqueImmutablePaths(t *testing.T) {
	first, cleanupFirst, err := writeRuntime()
	if err != nil {
		t.Fatalf("writeRuntime() first error = %v", err)
	}
	defer cleanupFirst()
	second, cleanupSecond, err := writeRuntime()
	if err != nil {
		t.Fatalf("writeRuntime() second error = %v", err)
	}
	defer cleanupSecond()
	if first == second {
		t.Fatalf("writeRuntime() returned the same path %q twice", first)
	}
}

func TestInitAndRecognizeConcurrent(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 100, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 100; x++ {
			if (x+y)%2 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}

	const calls = 8
	errs := make(chan error, calls)
	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := RecognizeContext(context.Background(), img)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			var diagnosticErr *DiagnosticError
			if !errors.As(err, &diagnosticErr) {
				t.Fatalf("RecognizeContext(context.Background(), ) error = %v, want OCR diagnostic error", err)
			}
		}
	}
}
