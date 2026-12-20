package ocr

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
)

func captchaGray(ctx context.Context, img image.Image) (*image.Gray, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, diagnostic("输入", "验证码图片为空或尺寸无效", nil)
	}
	b := img.Bounds()
	gray := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			gray.Pix[y*gray.Stride+x] = uint8((9797*uint32(c.R) + 19234*uint32(c.G) + 3737*uint32(c.B)) >> 15)
		}
	}
	return gray, nil
}

func captchaDilate(ctx context.Context, gray *image.Gray) (*image.Gray, error) {
	w, h := gray.Bounds().Dx(), gray.Bounds().Dy()
	dilated := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := 0; x < w; x++ {
			for ky := -1; ky <= 1; ky++ {
				for kx := -1; kx <= 0; kx++ {
					sx, sy := x+kx, y+ky
					if sx >= 0 && sx < w && sy >= 0 && sy < h && gray.Pix[sy*gray.Stride+sx] <= 190 {
						dilated.Pix[y*dilated.Stride+x] = 255
					}
				}
			}
		}
	}
	return dilated, nil
}

type resampleCoefficients struct {
	start   int
	weights []int32
}

func pillowCoefficients(inSize, outSize int) []resampleCoefficients {
	scale := float64(float32(inSize)) / float64(outSize)
	filterScale := math.Max(1, scale)
	support := 3 * filterScale
	coefficients := make([]resampleCoefficients, outSize)
	for i := range coefficients {
		center := (float64(i) + 0.5) * scale
		start := max(0, int(center-support+0.5))
		end := min(inSize, int(center+support+0.5))
		weights := make([]float64, end-start)
		var total float64
		for j := range weights {
			x := (float64(j+start) - center + 0.5) * (1 / filterScale)
			if x >= -3 && x < 3 {
				weights[j] = pillowSinc(x) * pillowSinc(x/3)
			}
			total += weights[j]
		}
		fixed := make([]int32, len(weights))
		for j, weight := range weights {
			if total != 0 {
				weight /= total
			}
			if weight < 0 {
				fixed[j] = int32(-0.5 + weight*(1<<22))
			} else {
				fixed[j] = int32(0.5 + weight*(1<<22))
			}
		}
		coefficients[i] = resampleCoefficients{start: start, weights: fixed}
	}
	return coefficients
}

func pillowSinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	x *= math.Pi
	return math.Sin(x) / x
}

func pillowClip(sum int64) uint8 { return uint8(max(0, min(255, sum>>22))) }

func pillowResizeGray(ctx context.Context, img *image.Gray, width, height int) (*image.Gray, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if width <= 0 || height <= 0 {
		return nil, diagnostic("缩放", fmt.Sprintf("目标尺寸=%dx%d", width, height), nil)
	}
	if w != width {
		coefficients := pillowCoefficients(w, width)
		horizontal := image.NewGray(image.Rect(0, 0, width, h))
		for y := 0; y < h; y++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for x, coeff := range coefficients {
				sum := int64(1 << 21)
				for j, weight := range coeff.weights {
					sum += int64(img.Pix[y*img.Stride+coeff.start+j]) * int64(weight)
				}
				horizontal.Pix[y*horizontal.Stride+x] = pillowClip(sum)
			}
		}
		img = horizontal
	}
	if h == height {
		return img, nil
	}
	coefficients := pillowCoefficients(h, height)
	output := image.NewGray(image.Rect(0, 0, width, height))
	for y, coeff := range coefficients {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := 0; x < width; x++ {
			sum := int64(1 << 21)
			for j, weight := range coeff.weights {
				sum += int64(img.Pix[(coeff.start+j)*img.Stride+x]) * int64(weight)
			}
			output.Pix[y*output.Stride+x] = pillowClip(sum)
		}
	}
	return output, nil
}

func captchaInput(ctx context.Context, img image.Image) ([]float32, int, error) {
	gray, err := captchaGray(ctx, img)
	if err != nil {
		return nil, 0, err
	}
	dilated, err := captchaDilate(ctx, gray)
	if err != nil {
		return nil, 0, err
	}
	width := int(float64(gray.Bounds().Dx()) * (64.0 / float64(gray.Bounds().Dy())))
	resized, err := pillowResizeGray(ctx, dilated, width, 64)
	if err != nil {
		return nil, 0, err
	}
	data := make([]float32, width*64)
	for y := 0; y < 64; y++ {
		for x := 0; x < width; x++ {
			data[y*width+x] = (float32(resized.Pix[y*resized.Stride+x])/255 - 0.5) / 0.5
		}
	}
	return data, width, nil
}
