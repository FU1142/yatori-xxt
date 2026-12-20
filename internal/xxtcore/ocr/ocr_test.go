package ocr

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeCTCOutput(t *testing.T) {
	got, err := decode([]int64{1, 5}, []int64{0, 1, 1, 0, 2})
	if err != nil {
		t.Fatalf("decode() error = %v", err)
	}
	if got != "掀袜" {
		t.Fatalf("decode() = %q, want %q", got, "掀袜")
	}
	got, err = decode([]int64{1, 3}, []int64{1, 0, 1})
	if err != nil || got != "掀掀" {
		t.Fatalf("blank-separated repeated character = %q, err=%v", got, err)
	}
	got, err = decode([]int64{1, 2}, []int64{0, 0})
	if err != nil || got != "" {
		t.Fatalf("all blanks = %q, err=%v", got, err)
	}
}

func readReferenceImage(t *testing.T, name string) image.Image {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func assertReferencePixels(t *testing.T, got *image.Gray, name string) {
	t.Helper()
	want := readReferenceImage(t, name)
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s bounds=%v want=%v", name, got.Bounds(), want.Bounds())
	}
	for y := 0; y < got.Bounds().Dy(); y++ {
		for x := 0; x < got.Bounds().Dx(); x++ {
			r, _, _, _ := want.At(x, y).RGBA()
			if actual := got.GrayAt(x, y).Y; actual != uint8(r>>8) {
				t.Fatalf("%s pixel(%d,%d)=%d want=%d", name, x, y, actual, r>>8)
			}
		}
	}
}

func TestCxKittyReferencePipeline(t *testing.T) {
	raw, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		ModelSHA256   string `json:"model_sha256"`
		CharsetSHA256 string `json:"charset_sha256"`
		Cases         []struct {
			Name, Text string
			Width      int
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if sha256Hex(modelData) != reference.ModelSHA256 {
		t.Fatal("reference model mismatch")
	}
	var charset []string
	if err := parseCharCode(getCharCode(), &charset); err != nil {
		t.Fatal(err)
	}
	canonical := []byte(strings.Join(charset, "\x00"))
	if sha256Hex(canonical) != reference.CharsetSHA256 {
		t.Fatal("reference charset mismatch")
	}
	for _, tc := range reference.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			ctx := context.Background()
			img := readReferenceImage(t, tc.Name)
			gray, err := captchaGray(ctx, img)
			if err != nil {
				t.Fatal(err)
			}
			assertReferencePixels(t, gray, tc.Name+"_gray")
			dilated, err := captchaDilate(ctx, gray)
			if err != nil {
				t.Fatal(err)
			}
			assertReferencePixels(t, dilated, tc.Name+"_dilated")
			resized, err := pillowResizeGray(ctx, dilated, tc.Width, 64)
			if err != nil {
				t.Fatal(err)
			}
			assertReferencePixels(t, resized, tc.Name+"_resized")
			input, width, err := captchaInput(ctx, img)
			if err != nil || width != tc.Width {
				t.Fatalf("width=%d err=%v", width, err)
			}
			want, err := os.ReadFile(filepath.Join("testdata", tc.Name+"_tensor.bin"))
			if err != nil {
				t.Fatal(err)
			}
			if len(want) != 4*len(input) {
				t.Fatal("tensor shape mismatch")
			}
			for i, v := range input {
				w := math.Float32frombits(binary.LittleEndian.Uint32(want[4*i:]))
				if math.Abs(float64(v-w)) > 1e-6 {
					t.Fatalf("tensor[%d]=%v want=%v", i, v, w)
				}
			}
		})
	}
}

func TestRecognizeCancellationWhileWaiting(t *testing.T) {
	sessionGate <- struct{}{}
	defer func() { <-sessionGate }()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	go func() { close(ready); cancel() }()
	<-ready
	_, err := RecognizeContext(ctx, image.NewGray(image.Rect(0, 0, 10, 10)))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
}

func TestDecodeReportsInvalidOutput(t *testing.T) {
	_, err := decode([]int64{1, 3}, []int64{0, -1, 0})
	var diagnosticErr *DiagnosticError
	if !errors.As(err, &diagnosticErr) || !strings.Contains(err.Error(), "position=1") || !strings.Contains(err.Error(), "raw_index=-1") {
		t.Fatalf("decode() error = %v, want complete output diagnostics", err)
	}
}
