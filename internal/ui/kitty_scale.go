package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
)

const (
	maxPreviewPixels = 800
	maxPreviewBytes  = 512 * 1024
)

func ensurePNG(data []byte) ([]byte, int, int, error) {
	if len(data) == 0 {
		return nil, 0, 0, fmt.Errorf("empty image data")
	}

	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= maxPreviewPixels && cfg.Height <= maxPreviewPixels && len(data) <= maxPreviewBytes {
			return data, cfg.Width, cfg.Height, nil
		}
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}

	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0, 0, fmt.Errorf("invalid image dimensions: %dx%d", width, height)
	}

	previewImg := img
	if width > maxPreviewPixels || height > maxPreviewPixels {
		previewImg = downscaleImage(img, maxPreviewPixels)
	}

	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, previewImg); err != nil {
		return nil, 0, 0, err
	}

	return buf.Bytes(), width, height, nil
}

func downscaleImage(src image.Image, maxDim int) image.Image {
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= maxDim && srcH <= maxDim {
		return src
	}

	dstW, dstH := srcW, srcH
	if srcW >= srcH {
		dstW = maxDim
		dstH = max(1, (srcH*maxDim)/srcW)
	} else {
		dstH = maxDim
		dstW = max(1, (srcW*maxDim)/srcH)
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	switch s := src.(type) {
	case *image.NRGBA:
		downscaleNRGBA(dst, s, bounds, srcW, srcH, dstW, dstH)
		return dst
	case *image.RGBA:
		downscaleRGBA(dst, s, bounds, srcW, srcH, dstW, dstH)
		return dst
	case *image.YCbCr:
		downscaleYCbCr(dst, s, bounds, srcW, srcH, dstW, dstH)
		return dst
	}

	for dy := range dstH {
		sy0 := bounds.Min.Y + (dy*srcH)/dstH
		sy1 := max(sy0+1, bounds.Min.Y+((dy+1)*srcH)/dstH)
		sy1 = min(sy1, bounds.Max.Y)

		for dx := range dstW {
			sx0 := bounds.Min.X + (dx*srcW)/dstW
			sx1 := max(sx0+1, bounds.Min.X+((dx+1)*srcW)/dstW)
			sx1 = min(sx1, bounds.Max.X)

			var rSum, gSum, bSum, aSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					r, g, b, a := readNRGBAPixel(src.At(sx, sy))
					rSum += uint64(r)
					gSum += uint64(g)
					bSum += uint64(b)
					aSum += uint64(a)
					count++
				}
			}

			if count == 0 {
				continue
			}
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: uint8(rSum / count),
				G: uint8(gSum / count),
				B: uint8(bSum / count),
				A: uint8(aSum / count),
			})
		}
	}

	return dst
}

func downscaleNRGBA(dst, src *image.NRGBA, bounds image.Rectangle, srcW, srcH, dstW, dstH int) {
	for dy := range dstH {
		sy0 := bounds.Min.Y + (dy*srcH)/dstH
		sy1 := min(bounds.Max.Y, max(sy0+1, bounds.Min.Y+((dy+1)*srcH)/dstH))
		dstRowOff := dy * dst.Stride

		for dx := range dstW {
			sx0 := bounds.Min.X + (dx*srcW)/dstW
			sx1 := min(bounds.Max.X, max(sx0+1, bounds.Min.X+((dx+1)*srcW)/dstW))

			var rSum, gSum, bSum, aSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				rowStart := (sy-src.Rect.Min.Y)*src.Stride + (sx0-src.Rect.Min.X)*4
				for sx := sx0; sx < sx1; sx++ {
					rSum += uint64(src.Pix[rowStart])
					gSum += uint64(src.Pix[rowStart+1])
					bSum += uint64(src.Pix[rowStart+2])
					aSum += uint64(src.Pix[rowStart+3])
					rowStart += 4
					count++
				}
			}
			if count == 0 {
				continue
			}
			dstOff := dstRowOff + dx*4
			dst.Pix[dstOff] = uint8(rSum / count)
			dst.Pix[dstOff+1] = uint8(gSum / count)
			dst.Pix[dstOff+2] = uint8(bSum / count)
			dst.Pix[dstOff+3] = uint8(aSum / count)
		}
	}
}

func downscaleRGBA(dst *image.NRGBA, src *image.RGBA, bounds image.Rectangle, srcW, srcH, dstW, dstH int) {
	for dy := range dstH {
		sy0 := bounds.Min.Y + (dy*srcH)/dstH
		sy1 := min(bounds.Max.Y, max(sy0+1, bounds.Min.Y+((dy+1)*srcH)/dstH))
		dstRowOff := dy * dst.Stride

		for dx := range dstW {
			sx0 := bounds.Min.X + (dx*srcW)/dstW
			sx1 := min(bounds.Max.X, max(sx0+1, bounds.Min.X+((dx+1)*srcW)/dstW))

			var rSum, gSum, bSum, aSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				rowStart := (sy-src.Rect.Min.Y)*src.Stride + (sx0-src.Rect.Min.X)*4
				for sx := sx0; sx < sx1; sx++ {
					r := uint64(src.Pix[rowStart])
					g := uint64(src.Pix[rowStart+1])
					b := uint64(src.Pix[rowStart+2])
					a := uint64(src.Pix[rowStart+3])
					if a > 0 && a < 255 {
						r = (r * 255) / a
						g = (g * 255) / a
						b = (b * 255) / a
					}
					rSum += r
					gSum += g
					bSum += b
					aSum += a
					rowStart += 4
					count++
				}
			}
			if count == 0 {
				continue
			}
			dstOff := dstRowOff + dx*4
			dst.Pix[dstOff] = uint8(rSum / count)
			dst.Pix[dstOff+1] = uint8(gSum / count)
			dst.Pix[dstOff+2] = uint8(bSum / count)
			dst.Pix[dstOff+3] = uint8(aSum / count)
		}
	}
}

func downscaleYCbCr(dst *image.NRGBA, src *image.YCbCr, bounds image.Rectangle, srcW, srcH, dstW, dstH int) {
	for dy := range dstH {
		sy0 := bounds.Min.Y + (dy*srcH)/dstH
		sy1 := min(bounds.Max.Y, max(sy0+1, bounds.Min.Y+((dy+1)*srcH)/dstH))
		dstRowOff := dy * dst.Stride

		for dx := range dstW {
			sx0 := bounds.Min.X + (dx*srcW)/dstW
			sx1 := min(bounds.Max.X, max(sx0+1, bounds.Min.X+((dx+1)*srcW)/dstW))

			var rSum, gSum, bSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					yi := src.YOffset(sx, sy)
					ci := src.COffset(sx, sy)
					r, g, b := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					rSum += uint64(r)
					gSum += uint64(g)
					bSum += uint64(b)
					count++
				}
			}
			if count == 0 {
				continue
			}
			dstOff := dstRowOff + dx*4
			dst.Pix[dstOff] = uint8(rSum / count)
			dst.Pix[dstOff+1] = uint8(gSum / count)
			dst.Pix[dstOff+2] = uint8(bSum / count)
			dst.Pix[dstOff+3] = 255
		}
	}
}

func readNRGBAPixel(c color.Color) (uint8, uint8, uint8, uint8) {
	if nrgba, ok := c.(color.NRGBA); ok {
		return nrgba.R, nrgba.G, nrgba.B, nrgba.A
	}
	nrgba := color.NRGBAModel.Convert(c).(color.NRGBA)
	return nrgba.R, nrgba.G, nrgba.B, nrgba.A
}
