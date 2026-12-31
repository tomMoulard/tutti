package photo_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tomMoulard/tutti/internal/photo"
)

// A red circle on a clear background, from ffmpeg, cwebp, and img2webp.
const (
	lossyWebP         = "UklGRpwAAABXRUJQVlA4WAoAAAAQAAAAHwAAHwAAQUxQSD4AAAABDzD/ERGCVSRZjRa48ImEJxWkIQUJTwBVczk4iOj/BOi9mzSKBKFCarCeOuSTg/3XIZ8arKcKSRA0iuSm51ZQOCA4AAAAEAMAnQEqIAAgAD7tcLFSqaYkoqgIATAdiWUAxkAWpxQAAP7l+j1xc2Rhr/8bx/ku/t32VA4tsAA="
	losslessWebP      = "UklGRlIAAABXRUJQVlA4TEYAAAAvH8AHEA8wHsM9HvMf8GAVSVajBS58IuFJBWlIQcITQNVcDg4i+j8Beu8mjSJBqJAarKcO+eRg/3XIpwbrqUISBI0iuek5"
	lossyAnimation    = "UklGRiIBAABXRUJQVlA4WAoAAAASAAAAHwAAHwAAQU5JTQYAAAD/////AABBTk1GkAAAAAIAAAIAABgAABgAAGQAAAJBTFBINgAAAAEPMP8REYJRJFuNhhMykII0rCGJIxtnc3AQ0f/AQDXSTHQzs+Wy6kUN/1flnC2XbqaZqEYwAFZQOCA6AAAAEAMAnQEqGQAZAD6RQpxKJaOioagIALASCWUAdgAAirawAP7svY/+6DLOGm3//6tD/1aH/q0P27AAAEFOTUZeAAAAAAAAAAAAHwAAHwAAZAAAAlZQOExFAAAALx/ABxAPMI+zEvMfOFhFktVogQufSHhSQRpSkPAEUDWXg4OI/k+A3rtJo0gQKqQG66lDPjnYfx3yqcF6qpAEQaNIbnoOAA=="
	losslessAnimation = "UklGRvAAAABXRUJQVlA4WAoAAAASAAAAHwAAHwAAQU5JTQYAAAD/////AABBTk1GXgAAAAAAAAAAAB8AAB8AAGQAAAJWUDhMRgAAAC8fwAcQDzAewz0e8x/wYBVJVqMFLnwi4UkFaUhBwhNA1VwODiL6PwF67yaNIkGokBqspw755GD/dcinBuupQhIEjSK56TlBTk1GXgAAAAAAAAAAAB8AAB8AAGQAAAJWUDhMRQAAAC8fwAcQDzCPsxLzHzhYRZLVaIELn0h4UkEaUpDwBFA1l4ODiP5PgN67SaNIECqkBuupQz452H8d8qnBeqqQBEGjSG56DgA="
	vp8Film           = "GkXfo59ChoEBQveBAULygQRC84EIQoKEd2VibUKHgQJChYECGFOAZwEAAAAAAAOwEU2bdLpNu4tTq4QVSalmU6yBoU27i1OrhBZUrmtTrIHYTbuMU6uEElTDZ1OsggE4TbuMU6uEHFO7a1OsggOa7AEAAAAAAABZAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAVSalmsirXsYMPQkBNgI1MYXZmNjMuMTYuMTAwV0GNTGF2ZjYzLjE2LjEwMESJiEB5AAAAAAAAFlSua9uuAQAAAAAAAFLXgQFzxYjgABT8QHZmp5yBACK1nIN1bmSIgQCGhVZfVlA4g4EBI+ODhAvrwgDglLCBILqBIJqBAlPAgQFVsIRVuYEBVe6BAewBAAAAAAAAAgAAElTDZ/xzc6BjwIBnyJpFo4dFTkNPREVSRIeNTGF2ZjYzLjE2LjEwMHNz1mPAi2PFiOAAFPxAdmanZ8ihRaOHRU5DT0RFUkSHlExhdmM2My4yNC4xMDAgbGlidnB4Z8ihRaOIRFVSQVRJT05Eh5MwMDowMDowMC40MDAwMDAwMDAAH0O2dUHb54EAoEGdob6BAAAA0AIAnQEqIAAgAABHCIWFiIWEiAICAnWqA/gCCCEIPQD++/Bv/7kA9kA9kA/hP//oj/9Ef/oj//0OAHWhQVmmQVbugQGlQVBQDACdASogACAAAEcIhYWIhYSIAgIAV4D/JfwB7wf6B+AP7HWaX8U/ID8QNIv8gOYB/lf4Z6ir+FeuB/un5AewL+A/hL1AX8L/gn8r/jf66f0//7coD+gPtf2x5ZEckqE6UJri+HYVdoLzvAD+/oUUNxeeiZfdV6gNRBlNqtcHSdeinA/8sSGlYTFhI9T22tBfgjjX2DGG2oC2ek3HIVYYimQXv/K8+Fk+Qndwv2AB4D0FlJrSt8hzKdpFcJ4oqWHWpGjcKFbD8ZQ4y8cp//yfacCiYxhIm8BTSa97LYIpITUlMYnd52ijmFoGjCvsAn/8cHZQ8d6zRvXl/ZU5kG//94a6c8jChBji2MsCX5f/+g2U6HzTQNVvkQX/JANlJkq2joX4iA/6tQkniOIbS/W/hfZ5k+1mZDI6clNqjqwj//8xLdvf/965lZNUKCRmAACgtqGVgQDIALEBAAEQEAAYABhYL/QACHAAdaGYppbugQGlkbEBAAEQEAAYABhYL/QACHAA+4L/OBxTu2uRu4+zgQC3iveBAfGCAbnwgQM="
	vp9Film           = "GkXfo59ChoEBQveBAULygQRC84EIQoKEd2VibUKHgQJChYECGFOAZwEAAAAAAANUEU2bdLpNu4tTq4QVSalmU6yBoU27i1OrhBZUrmtTrIHYTbuMU6uEElTDZ1OsggE4TbuMU6uEHFO7a1OsggM+7AEAAAAAAABZAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAVSalmsirXsYMPQkBNgI1MYXZmNjMuMTYuMTAwV0GNTGF2ZjYzLjE2LjEwMESJiEB5AAAAAAAAFlSua9uuAQAAAAAAAFLXgQFzxYjGeqS0oY3EgZyBACK1nIN1bmSIgQCGhVZfVlA5g4EBI+ODhAvrwgDglLCBILqBIJqBAlPAgQFVsIRVuYEBVe6BAewBAAAAAAAAAgAAElTDZ0CAc3OgY8CAZ8iaRaOHRU5DT0RFUkSHjUxhdmY2My4xNi4xMDBzc9pjwItjxYjGeqS0oY3EgWfIpUWjh0VOQ09ERVJEh5hMYXZjNjMuMjQuMTAwIGxpYnZweC12cDlnyKFFo4hEVVJBVElPTkSHkzAwOjAwOjAwLjQwMDAwMDAwMAAfQ7Z1QXrngQCgQUChrIEAAACCSYNCAAHwAfYAOCQcGEIAADBgAAAQ3//3kwf////3Ix/////4R6AAdaFBDqZBC+6BAaVBBYJJg0IAAfAB9gg4JBwYQgAA8Hyxex2a0U7gwVF5t5AAAHZ6k3IYxIlWlSWi+vhuryp/5mRVSXuP5yXC0xRNVHS+jJjChFZ+4JgyH3Zwa5+N2ti7ZECgmFaamuH5lNnD7hfatAAYQVbwj2lpABhIKfyEXdk7OKa9HZDA/G1Vfex572IxpGKIHbAd6+XE5RuIs9X36V2xt9tzIdP2BX4pkNwA0v3tzpJGzawzfi8RBzTPkT2cJnUQJ3WZEFcBAC4Ctoewr/GWnJp8Z3Q4MDLWuSY8ZyuYoy72aGg9Ti7SvgM2f1Dj8Y1Uujvol9l+EuMuU/XCQxz0o7nRvwn8q/+XNm3p9SAAAKCyoZOBAMgAhgBAkpwASUAAAyAAAENAdaGWppTugQGlj4YAQJKcEElAAAMgAABDQPuC/zgcU7trkbuPs4EAt4r3gQHxggG+8IED"
)

func decoded(t *testing.T, text string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// disc draws a circle, and writes the picture as a PNG.
func disc(t *testing.T, radius float64, on, behind color.Color) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			m.Set(x, y, behind)
			if math.Hypot(float64(x-20), float64(y-20)) < radius {
				m.Set(x, y, on)
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// smallFirstPicture is a GIF whose first picture is only a part of it.
func smallFirstPicture(t *testing.T) []byte {
	t.Helper()
	m := image.NewPaletted(image.Rect(10, 10, 20, 20), color.Palette{color.NRGBA{200, 20, 20, 255}, color.Transparent})
	var b bytes.Buffer
	err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{m}, Delay: []int{0}, Config: image.Config{ColorModel: m.Palette, Width: 40, Height: 40}})
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// largeFirstPicture is an animated WebP of 32 by 32 pixels, but its first
// picture tells that it has 16384 by 16384 pixels of one color.
func largeFirstPicture(t *testing.T) []byte {
	t.Helper()
	const large = 1<<14 - 1
	data := decoded(t, losslessAnimation)
	frame := bytes.Index(data, []byte("ANMF")) + 8
	copy(data[frame+6:], []byte{large & 0xff, large >> 8, 0, large & 0xff, large >> 8, 0})
	picture := bytes.Index(data, []byte("VP8L")) + 8
	copy(data[picture:], []byte{0x2f, 0xff, 0xff, 0xff, 0x1f, 0x88, 0x88, 0x08})
	return data
}

// It is not parallel, because it measures the memory.
func TestLargeFirstPictureTakesNoMemory(t *testing.T) { //nolint:paralleltest // The memory is the one of all the tests.
	data := largeFirstPicture(t)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if got := photo.LookClear(data); got != photo.NotClear {
		t.Errorf("a small WebP with a large first picture = %q", got)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Errorf("the look took %d MB", used>>20)
	}
}

func TestLookClear(t *testing.T) {
	t.Parallel()
	red, black, white := color.NRGBA{200, 20, 20, 255}, color.NRGBA{10, 10, 10, 255}, color.NRGBA{250, 250, 250, 255}
	none, shadow := color.NRGBA{}, color.NRGBA{0, 0, 0, 100}
	lossy := decoded(t, lossyWebP)
	for name, x := range map[string]struct {
		data []byte
		want photo.Clear
	}{
		"a sticker":                    {disc(t, 15, red, none), photo.Colored},
		"a dark logo":                  {disc(t, 15, black, none), photo.Dark},
		"a light logo":                 {disc(t, 15, white, none), photo.Light},
		"a picture that is all clear":  {disc(t, 0, red, none), photo.NotClear},
		"a white background":           {disc(t, 15, red, white), photo.NotClear},
		"a shadow at the edge":         {disc(t, 15, red, shadow), photo.NotClear},
		"a photo with clear corners":   {disc(t, 27, red, none), photo.NotClear},
		"a GIF":                        {smallFirstPicture(t), photo.Colored},
		"a WebP":                       {decoded(t, losslessWebP), photo.Colored},
		"a WebP with losses":           {lossy, photo.Colored},
		"an animated WebP":             {decoded(t, losslessAnimation), photo.Colored},
		"an animated WebP with losses": {decoded(t, lossyAnimation), photo.Colored},
		"a WebP that stops":            {lossy[:60], photo.NotClear},
		"an animated WebP that stops":  {decoded(t, lossyAnimation)[:100], photo.NotClear},
		"a WebP without a picture":     {lossy[:30], photo.NotClear},
		"a text":                       {[]byte("png"), photo.NotClear},
		"a very large picture":         {encodeHead(t, 5000, 5000), photo.NotClear},
	} {
		if got := photo.LookClear(x.data); got != x.want {
			t.Errorf("%s: %q, not %q", name, got, x.want)
		}
	}
}

// encodeHead is a PNG that tells a large size and has no pixels.
func encodeHead(t *testing.T, w, h int) []byte {
	t.Helper()
	return encode(t, w, h, color.NRGBA{})[:100]
}

func TestLookClearInAFilm(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("this computer has no ffmpeg")
	}
	for name, film := range map[string]string{"VP8": vp8Film, "VP9": vp9Film} {
		if got := photo.LookFilm(t.Context(), decoded(t, film)); got != photo.Colored {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The computer of the CI has no ffmpeg, so this test brings a program for it.
func TestFilmGoesThroughFFmpeg(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	film := decoded(t, vp9Film)
	program := func(script string) {
		if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("#!/bin/sh\n"+script), 0o700); err != nil { //nolint:gosec // It is a program.
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "frame.png"), disc(t, 15, color.White, color.Transparent), 0o600); err != nil {
		t.Fatal(err)
	}
	program("cat > /dev/null; cat '" + dir + "/frame.png'")
	if got := photo.LookFilm(t.Context(), film); got != photo.Light {
		t.Errorf("a film = %q", got)
	}
	program("exit 1")
	if got := photo.LookFilm(t.Context(), film); got != photo.NotClear {
		t.Errorf("a film that ffmpeg refuses = %q", got)
	}
}

func TestFilmDoesNotStartWithoutItsReader(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if got := photo.LookFilm(stopped, decoded(t, vp9Film)); got != photo.NotClear {
		t.Errorf("a film without a reader = %q", got)
	}
	if got := photo.LookFilm(t.Context(), []byte("film")); got != photo.NotClear {
		t.Errorf("a film without clear pixels = %q", got)
	}
}

func TestCanBeClear(t *testing.T) {
	t.Parallel()
	for mediaType, want := range map[string]bool{"image/png": true, "video/webm": false, "image/jpeg": false, "text/plain": false} {
		if photo.CanBeClear(mediaType) != want {
			t.Errorf("%s: %t", mediaType, !want)
		}
	}
}
