package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"reflect"
)

func SlideOffset(ctx context.Context, background, cutout image.Image) (int, error) {
	if ctx == nil {
		return 0, errors.New("滑块识别缺少上下文")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	bg, err := sliderPixels(ctx, background)
	if err != nil {
		return 0, fmt.Errorf("滑块背景: %w", err)
	}
	cut, err := sliderPixels(ctx, cutout)
	if err != nil {
		return 0, fmt.Errorf("滑块图片: %w", err)
	}
	y, err := sliderFirstContourY(ctx, cut)
	if err != nil {
		return 0, err
	}
	template := cut.slice(y+2, y+44, 8, 48)
	search := bg.slice(y-2, y+50, 0, bg.width)
	x, err := sliderMatch(ctx, search, template)
	if err != nil {
		return 0, err
	}
	return x - 5, nil
}

type sliderImage struct {
	width, height int
	pixels        [][3]uint8
}

func sliderPixels(ctx context.Context, img image.Image) (sliderImage, error) {
	if img == nil || (reflect.ValueOf(img).Kind() == reflect.Pointer && reflect.ValueOf(img).IsNil()) {
		return sliderImage{}, errors.New("图片为空")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 || w > int(^uint(0)>>1)/h {
		return sliderImage{}, fmt.Errorf("图片尺寸无效: %v", bounds)
	}
	result := sliderImage{width: w, height: h, pixels: make([][3]uint8, w*h)}
	for y := 0; y < h; y++ {
		if err := ctx.Err(); err != nil {
			return sliderImage{}, err
		}
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch raw := img.At(bounds.Min.X+x, bounds.Min.Y+y).(type) {
			case color.NRGBA:
				c = raw
			case color.NRGBA64:
				c = color.NRGBA{R: uint8(raw.R >> 8), G: uint8(raw.G >> 8), B: uint8(raw.B >> 8)}
			default:
				c = color.NRGBAModel.Convert(raw).(color.NRGBA)
			}
			result.pixels[y*w+x] = [3]uint8{c.B, c.G, c.R}
		}
	}
	return result, nil
}

func sliderGray(c [3]uint8) uint8 {
	return uint8((3735*int(c[0]) + 19235*int(c[1]) + 9798*int(c[2]) + (1 << 14)) >> 15)
}

func sliderFirstContourY(ctx context.Context, img sliderImage) (int, error) {
	w, h := img.width+2, img.height+2
	foreground := make([]bool, w*h)
	for y := 0; y < img.height; y++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		for x := 0; x < img.width; x++ {
			foreground[(y+1)*w+x+1] = sliderGray(img.pixels[y*img.width+x]) != 0
		}
	}
	exterior := make([]bool, w*h)
	queue := []int{0}
	exterior[0] = true
	for head := 0; head < len(queue); head++ {
		if head%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		p := queue[head]
		x, y := p%w, p/w
		for _, d := range [4]image.Point{{X: -1}, {X: 1}, {Y: -1}, {Y: 1}} {
			nx, ny := x+d.X, y+d.Y
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				continue
			}
			n := ny*w + nx
			if !foreground[n] && !exterior[n] {
				exterior[n] = true
				queue = append(queue, n)
			}
		}
	}
	visited := make([]bool, w*h)
	firstY := -1
	for y := 1; y < h-1; y++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		for x := 1; x < w-1; x++ {
			p := y*w + x
			if !foreground[p] || visited[p] {
				continue
			}
			queue = append(queue[:0], p)
			visited[p] = true
			isExternal := false
			for head := 0; head < len(queue); head++ {
				if head%1024 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, err
					}
				}
				q := queue[head]
				if exterior[q-1] || exterior[q+1] || exterior[q-w] || exterior[q+w] {
					isExternal = true
				}
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						n := q + dy*w + dx
						if foreground[n] && !visited[n] {
							visited[n] = true
							queue = append(queue, n)
						}
					}
				}
			}
			if isExternal {
				firstY = y - 1
			}
		}
	}
	if firstY < 0 {
		return 0, errors.New("滑块图片缺少外轮廓")
	}
	return firstY, nil
}

func sliderSliceIndex(index, length int) int {
	if index < 0 {
		index += length
	}
	return max(0, min(index, length))
}

func (img sliderImage) slice(y0, y1, x0, x1 int) sliderImage {
	y0, y1 = sliderSliceIndex(y0, img.height), sliderSliceIndex(y1, img.height)
	x0, x1 = sliderSliceIndex(x0, img.width), sliderSliceIndex(x1, img.width)
	w, h := max(x1-x0, 0), max(y1-y0, 0)
	result := sliderImage{width: w, height: h, pixels: make([][3]uint8, w*h)}
	for y := 0; y < h; y++ {
		copy(result.pixels[y*w:(y+1)*w], img.pixels[(y+y0)*img.width+x0:(y+y0)*img.width+x0+w])
	}
	return result
}

func sliderMatch(ctx context.Context, search, template sliderImage) (int, error) {
	if search.width <= 0 || search.height <= 0 || template.width <= 0 || template.height <= 0 {
		return 0, errors.New("滑块轮廓裁剪后图片为空")
	}
	if search.width < template.width || search.height < template.height {
		if search.width > template.width || search.height > template.height {
			return 0, errors.New("滑块模板与背景尺寸不兼容")
		}
		search, template = template, search
	}
	area := float64(template.width * template.height)
	var templateSum [3]float64
	var templateSquare [3]float64
	for _, p := range template.pixels {
		for c, value := range p {
			v := float64(value)
			templateSum[c] += v
			templateSquare[c] += v * v
		}
	}
	var templateMean [3]float64
	var variance float64
	for c := range templateSum {
		templateMean[c] = templateSum[c] / area
		sdv := math.Sqrt(math.Max(templateSquare[c]/area-templateMean[c]*templateMean[c], 0))
		variance += sdv * sdv
	}
	if variance < 2.220446049250313e-16 {
		return 0, nil
	}
	templateNorm := math.Sqrt(variance) / math.Sqrt(1/area)
	bestX := 0
	bestScore := float32(-math.MaxFloat32)
	for y := 0; y <= search.height-template.height; y++ {
		for x := 0; x <= search.width-template.width; x++ {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			var sums [3]float64
			var squares float64
			var products [3]float64
			for ty := 0; ty < template.height; ty++ {
				for tx := 0; tx < template.width; tx++ {
					a := search.pixels[(y+ty)*search.width+x+tx]
					b := template.pixels[ty*template.width+tx]
					for c := 0; c < 3; c++ {
						v := float64(a[c])
						sums[c] += v
						squares += v * v
						products[c] += v * float64(b[c])
					}
				}
			}
			cross := float32(products[0])
			cross += float32(products[1])
			cross += float32(products[2])
			num := float64(cross)
			var windowMeanSquare float64
			for c, sum := range sums {
				num -= sum * templateMean[c]
				windowMeanSquare += sum * sum
			}
			diff := math.Max(squares-windowMeanSquare/area, 0)
			denom := 0.0
			if diff > math.Min(0.5, 10*1.1920928955078125e-7*squares) {
				denom = math.Sqrt(diff) * templateNorm
			}
			if math.Abs(num) < denom {
				num /= denom
			} else if math.Abs(num) < denom*1.125 {
				if num > 0 {
					num = 1
				} else {
					num = -1
				}
			} else {
				num = 0
			}
			score := float32(num)
			if score > bestScore {
				bestScore, bestX = score, x
			}
		}
	}
	return bestX, nil
}
