// Package photo makes the small photos of the persons.
package photo

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Reads a PNG.
	"net/http"
)

const (
	// Side is the largest width and height of a photo.
	Side = 256
	// MaxInput is the largest picture that Small reads.
	MaxInput = 8 << 20
	// maxPixels stops a small file that opens to a very large picture.
	maxPixels = 50_000_000
	// maxAsIs is the largest size of a picture that stays as it is.
	maxAsIs = 64 << 10
	quality = 82
)

// ErrPicture is the error for a file that is not a good picture.
var ErrPicture = errors.New("this file is not a PNG, a JPEG, or a small WebP picture")

// Small returns a JPEG of a picture that is not larger than Side, without the
// place and the date in the file. A WebP picture must be small already, and it
// stays as it is.
func Small(data []byte) ([]byte, error) {
	if len(data) > MaxInput {
		return nil, ErrPicture
	}
	switch http.DetectContentType(data) {
	case "image/webp":
		if len(data) <= maxAsIs {
			return data, nil
		}
		return nil, ErrPicture
	case "image/png", "image/jpeg":
	default:
		return nil, ErrPicture
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || size.Width > maxPixels/size.Height {
		return nil, ErrPicture
	}
	in, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrPicture
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(in), &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shrink gives each new pixel the mean color of the old ones in its place. The
// transparent parts are white.
func shrink(in image.Image) *image.RGBA {
	b := in.Bounds()
	full := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(full, full.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(full, full.Bounds(), in, b.Min, draw.Over)
	longest := max(b.Dx(), b.Dy())
	if longest <= Side {
		return full
	}
	w, h := max(1, b.Dx()*Side/longest), max(1, b.Dy()*Side/longest)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		top, bottom := y*b.Dy()/h, (y+1)*b.Dy()/h
		for x := range w {
			left, right := x*b.Dx()/w, (x+1)*b.Dx()/w
			var sum [3]int
			for row := top; row < bottom; row++ {
				line := full.Pix[full.PixOffset(left, row):full.PixOffset(right, row)]
				for i := 0; i < len(line); i += 4 {
					sum[0], sum[1], sum[2] = sum[0]+int(line[i]), sum[1]+int(line[i+1]), sum[2]+int(line[i+2])
				}
			}
			n := (bottom - top) * (right - left)
			out.SetRGBA(x, y, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), 255}) //nolint:gosec // A mean of bytes is a byte.
		}
	}
	return out
}
