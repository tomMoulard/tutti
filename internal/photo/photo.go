// Package photo makes the small photos of the persons.
package photo

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
)

const (
	// ProfileSide is the largest side of the photo that the networks show.
	ProfileSide = 640
	// minProfile is the smallest side that Telegram accepts.
	minProfile = 160
	// Side is the largest width and height of a photo.
	Side = 256
	// modelSide is the largest side that the models look at.
	modelSide = 1568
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

// ErrProfile is the error for a picture that cannot be a profile photo.
var ErrProfile = fmt.Errorf("use a JPEG or a PNG picture of %d by %d pixels or more", minProfile, minProfile)

// Profile returns the middle of a picture as a square JPEG for the networks,
// without the place and the date in the file.
func Profile(data []byte) ([]byte, error) {
	in, err := decode(data)
	if err != nil {
		return nil, ErrProfile
	}
	b := in.Bounds()
	side := min(b.Dx(), b.Dy())
	if side < minProfile {
		return nil, ErrProfile
	}
	from := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	return encode(shrink(in, image.Rectangle{Min: from, Max: from.Add(image.Pt(side, side))}, ProfileSide))
}

// Small returns a JPEG of a picture that is not larger than Side, without the
// place and the date in the file. A WebP picture must be small already, and it
// stays as it is.
func Small(data []byte) ([]byte, error) {
	if len(data) <= maxAsIs && http.DetectContentType(data) == "image/webp" {
		return data, nil
	}
	in, err := decode(data)
	if err != nil {
		return nil, err
	}
	return encode(shrink(in, in.Bounds(), Side))
}

// ForModel returns a JPEG that a model can read, without the place and the date
// in the file.
func ForModel(data []byte) ([]byte, error) {
	in, err := decode(data)
	if err != nil {
		return nil, err
	}
	return encode(shrink(in, in.Bounds(), modelSide))
}

// OnWhite returns a PNG with white in place of its clear background. A picture
// without one, and a file that it cannot read, stay as they are.
func OnWhite(data []byte) []byte {
	in, err := decode(data)
	if err != nil {
		return data
	}
	if full, ok := in.(interface{ Opaque() bool }); ok && full.Opaque() {
		return data
	}
	var out bytes.Buffer
	if png.Encode(&out, onWhite(in, in.Bounds())) != nil {
		return data
	}
	return out.Bytes()
}

// decode opens a PNG or a JPEG that is not too large.
func decode(data []byte) (image.Image, error) {
	kind := http.DetectContentType(data)
	if len(data) > MaxInput || (kind != "image/png" && kind != "image/jpeg") {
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
	return in, nil
}

func encode(m image.Image) ([]byte, error) {
	var out bytes.Buffer
	err := jpeg.Encode(&out, m, &jpeg.Options{Quality: quality})
	return out.Bytes(), err
}

// onWhite copies the part b of a picture on a white background.
func onWhite(in image.Image, b image.Rectangle) *image.RGBA {
	full := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(full, full.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(full, full.Bounds(), in, b.Min, draw.Over)
	return full
}

// shrink makes a copy of the part b of a picture. No side of the copy is larger
// than side. Each new pixel has the mean color of the old ones in its place. The
// transparent parts are white.
func shrink(in image.Image, b image.Rectangle, side int) *image.RGBA {
	full := onWhite(in, b)
	longest := max(b.Dx(), b.Dy())
	if longest <= side {
		return full
	}
	w, h := max(1, b.Dx()*side/longest), max(1, b.Dy()*side/longest)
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
