package ocr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSlideOffsetCxKittyReference(t *testing.T) {
	manifestBytes, err := os.ReadFile(filepath.Join("slider_testdata", "reference.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Reference string `json:"reference"`
		OpenCV    string `json:"opencv"`
		NumPy     string `json:"numpy"`
		Cases     []struct {
			Name       string    `json:"name"`
			Background string    `json:"background"`
			Cutout     string    `json:"cutout"`
			SHA256     [2]string `json:"sha256"`
			ContourY   int       `json:"contour_y"`
			Offset     int       `json:"offset"`
			Error      bool      `json:"error"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Reference != "CxKitty e02db4db5b385de7a77450685779be6055045c62 cxapi/captcha/image.py" || manifest.OpenCV != "4.9.0" || manifest.NumPy != "1.26.4" || len(manifest.Cases) < 13 {
		t.Fatalf("unexpected reference provenance: %+v", manifest)
	}
	for _, test := range manifest.Cases {
		t.Run(test.Name, func(t *testing.T) {
			images := [2]image.Image{}
			for i, name := range [2]string{test.Background, test.Cutout} {
				data, err := os.ReadFile(filepath.Join("slider_testdata", name))
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(data)
				if actual := hex.EncodeToString(sum[:]); actual != test.SHA256[i] {
					t.Fatalf("%s SHA-256 = %s, want %s", name, actual, test.SHA256[i])
				}
				images[i], err = png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			cutout, err := sliderPixels(ctx, images[1])
			if err != nil {
				t.Fatal(err)
			}
			y, contourErr := sliderFirstContourY(ctx, cutout)
			if test.ContourY < 0 {
				if contourErr == nil {
					t.Fatalf("contour y = %d, want missing-contour error", y)
				}
			} else if contourErr != nil || y != test.ContourY {
				t.Fatalf("contours[0] boundingRect y = %d, err = %v, OpenCV = %d", y, contourErr, test.ContourY)
			}
			actual, err := SlideOffset(ctx, images[0], images[1])
			if test.Error {
				if err == nil {
					t.Fatalf("SlideOffset() = %d, want reference input rejection", actual)
				}
				return
			}
			if err != nil || actual != test.Offset {
				t.Fatalf("SlideOffset() = %d, err = %v; CxKitty/OpenCV = %d", actual, err, test.Offset)
			}
		})
	}
}

func TestSlideOffsetInvalidInputs(t *testing.T) {
	valid := image.NewNRGBA(image.Rect(0, 0, 64, 80))
	var typedNil *image.NRGBA
	for _, test := range []struct {
		name       string
		ctx        context.Context
		background image.Image
		cutout     image.Image
	}{
		{name: "nil context", background: valid, cutout: valid},
		{name: "nil background", ctx: context.Background(), cutout: valid},
		{name: "typed nil background", ctx: context.Background(), background: typedNil, cutout: valid},
		{name: "nil cutout", ctx: context.Background(), background: valid},
		{name: "empty background", ctx: context.Background(), background: image.NewNRGBA(image.Rectangle{}), cutout: valid},
		{name: "empty cutout", ctx: context.Background(), background: valid, cutout: image.NewNRGBA(image.Rectangle{})},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := SlideOffset(test.ctx, test.background, test.cutout); err == nil {
				t.Fatal("SlideOffset() accepted invalid input")
			}
		})
	}
}

func TestSlideOffsetCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SlideOffset(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("SlideOffset() error = %v, want context.Canceled", err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	img := sliderCancelImage{Image: image.NewNRGBA(image.Rect(0, 0, 64, 80)), cancel: cancel}
	if _, err := SlideOffset(ctx, img, img); !errors.Is(err, context.Canceled) {
		t.Fatalf("SlideOffset() during decoding error = %v, want context.Canceled", err)
	}
}

type sliderCancelImage struct {
	image.Image
	cancel context.CancelFunc
}

func (img sliderCancelImage) At(x, y int) color.Color {
	img.cancel()
	return img.Image.At(x, y)
}

func TestSliderPixelsPreservesStraightColorAndBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(11, 23, 13, 24))
	img.SetNRGBA(11, 23, color.NRGBA{R: 199, G: 83, B: 27, A: 0})
	img.SetNRGBA(12, 23, color.NRGBA{R: 19, G: 173, B: 227, A: 64})
	actual, err := sliderPixels(context.Background(), img)
	if err != nil {
		t.Fatal(err)
	}
	if actual.width != 2 || actual.height != 1 || actual.pixels[0] != [3]uint8{27, 83, 199} || actual.pixels[1] != [3]uint8{227, 173, 19} {
		t.Fatalf("straight BGR pixels = %+v", actual)
	}
}

func TestSliderMatchRejectsCrossedDimensions(t *testing.T) {
	search := sliderImage{width: 2, height: 3, pixels: make([][3]uint8, 6)}
	template := sliderImage{width: 3, height: 2, pixels: make([][3]uint8, 6)}
	if _, err := sliderMatch(context.Background(), search, template); err == nil {
		t.Fatal("sliderMatch() accepted dimensions OpenCV cannot swap")
	}
}
