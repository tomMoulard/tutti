package photo_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/tomMoulard/tutti/internal/photo"
)

func encode(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSmall(t *testing.T) {
	t.Parallel()
	red := color.NRGBA{200, 10, 10, 255}
	for name, x := range map[string]struct{ w, h, outW, outH int }{
		"small":  {40, 30, 40, 30},
		"square": {600, 600, 256, 256},
		"wide":   {1000, 500, 256, 128},
		"line":   {2, 1000, 1, 256},
	} {
		out, err := photo.Small(encode(t, x.w, x.h, red))
		if err != nil {
			t.Fatal(name, err)
		}
		m, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(name, err)
		}
		if s := m.Bounds(); s.Dx() != x.outW || s.Dy() != x.outH {
			t.Errorf("%s: size = %v", name, s)
		}
		if r, g, _, _ := m.At(0, 0).RGBA(); r>>8 < 190 || g>>8 > 25 {
			t.Errorf("%s: color = %d %d", name, r>>8, g>>8)
		}
	}
	clear, err := photo.Small(encode(t, 300, 300, color.NRGBA{}))
	if err != nil {
		t.Fatal(err)
	}
	if m, err := jpeg.Decode(bytes.NewReader(clear)); err != nil {
		t.Error(err)
	} else if r, _, _, _ := m.At(5, 5).RGBA(); r>>8 < 250 {
		t.Errorf("a transparent part = %d", r>>8)
	}
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	if out, err := photo.Small(webp); err != nil || !bytes.Equal(out, webp) {
		t.Errorf("webp = %q, %v", out, err)
	}
}

func TestOnWhite(t *testing.T) {
	t.Parallel()
	m, err := png.Decode(bytes.NewReader(photo.OnWhite(encode(t, 6, 4, color.NRGBA{}))))
	if err != nil {
		t.Fatal(err)
	}
	if s := m.Bounds(); s.Dx() != 6 || s.Dy() != 4 || color.NRGBAModel.Convert(m.At(5, 3)) != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("a clear picture becomes %v with %v", s, m.At(5, 3))
	}
	for name, data := range map[string][]byte{"full": encode(t, 6, 4, color.NRGBA{200, 10, 10, 255}), "no picture": []byte("x")} {
		if !bytes.Equal(photo.OnWhite(data), data) {
			t.Errorf("%s: the file is not the same", name)
		}
	}
}

func TestProfile(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct{ w, h, side int }{
		"large": {1000, 1000, 640},
		"wide":  {640, 360, 360},
		"tall":  {900, 1600, 640},
		"least": {160, 200, 160},
	} {
		out, err := photo.Profile(encode(t, x.w, x.h, color.White))
		if err != nil {
			t.Fatal(name, err)
		}
		if m, err := jpeg.DecodeConfig(bytes.NewReader(out)); err != nil || m.Width != x.side || m.Height != x.side {
			t.Errorf("%s: %d x %d, %v", name, m.Width, m.Height, err)
		}
	}
	// The middle of the picture stays.
	wide := image.NewNRGBA(image.Rect(0, 0, 600, 200))
	for i := range wide.Pix {
		wide.Pix[i] = 255
	}
	for y := range 200 {
		for x := 200; x < 400; x++ {
			wide.Set(x, y, color.Black)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, wide); err != nil {
		t.Fatal(err)
	}
	out, err := photo.Profile(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	m, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{2, 100, 197} {
		if r, _, _, _ := m.At(x, 100).RGBA(); r>>8 > 20 {
			t.Errorf("the color at %d = %d", x, r>>8)
		}
	}
	for name, data := range map[string][]byte{
		"text":  []byte("hello"),
		"WebP":  []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"small": encode(t, 640, 159, color.White),
	} {
		if _, err := photo.Profile(data); err == nil {
			t.Errorf("%s works", name)
		}
	}
}

func TestSmallRefuses(t *testing.T) {
	t.Parallel()
	good := encode(t, 20, 20, color.White)
	bomb := bytes.Clone(good)
	copy(bomb[16:24], []byte{0, 0, 0xff, 0xff, 0, 0, 0xff, 0xff}) // The size in the header.
	for name, data := range map[string][]byte{
		"nothing":    nil,
		"text":       []byte("hello"),
		"cut header": good[:20],
		"cut":        good[:50],
		"bomb":       bomb,
		"large":      append(good, make([]byte, photo.MaxInput)...),
		"large webp": append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 70<<10)...),
	} {
		if _, err := photo.Small(data); !errors.Is(err, photo.ErrPicture) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
