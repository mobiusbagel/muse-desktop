package companionapp

import (
	"image"
	"image/color"
	"math"
)

// ScaleBilinear resamples img to width×height with bilinear
// interpolation. It stands in for Electron NativeImage.resize
// (0.8.x's scaler): screenshots are the only input, downscale is
// the only direction used, and bilinear is more than adequate for
// that. Written here rather than pulling golang.org/x/image to
// keep the dependency set at milestone 1's standard.
func ScaleBilinear(img image.Image, width, height int) image.Image {
	src := toRGBA(img)
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	if sw <= 0 || sh <= 0 || width <= 0 || height <= 0 {
		return dst
	}
	xRatio := float64(sw) / float64(width)
	yRatio := float64(sh) / float64(height)
	for y := 0; y < height; y++ {
		// Center-aligned sampling, matching typical resize math.
		srcY := (float64(y)+0.5)*yRatio - 0.5
		y0 := int(math.Floor(srcY))
		fy := srcY - float64(y0)
		if y0 < 0 {
			y0, fy = 0, 0
		}
		if y0 >= sh-1 {
			y0, fy = sh-1, 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		for x := 0; x < width; x++ {
			srcX := (float64(x)+0.5)*xRatio - 0.5
			x0 := int(math.Floor(srcX))
			fx := srcX - float64(x0)
			if x0 < 0 {
				x0, fx = 0, 0
			}
			if x0 >= sw-1 {
				x0, fx = sw-1, 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			c00 := src.RGBAAt(sb.Min.X+x0, sb.Min.Y+y0)
			c10 := src.RGBAAt(sb.Min.X+x1, sb.Min.Y+y0)
			c01 := src.RGBAAt(sb.Min.X+x0, sb.Min.Y+y1)
			c11 := src.RGBAAt(sb.Min.X+x1, sb.Min.Y+y1)
			dst.SetRGBA(x, y, color.RGBA{
				R: bilerp(c00.R, c10.R, c01.R, c11.R, fx, fy),
				G: bilerp(c00.G, c10.G, c01.G, c11.G, fx, fy),
				B: bilerp(c00.B, c10.B, c01.B, c11.B, fx, fy),
				A: bilerp(c00.A, c10.A, c01.A, c11.A, fx, fy),
			})
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bottom := float64(c01)*(1-fx) + float64(c11)*fx
	v := top*(1-fy) + bottom*fy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}
