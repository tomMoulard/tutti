package photo

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/draw"
	_ "image/gif" // Reads a GIF.
	"log/slog"
	"os/exec"
	"slices"
	"time"

	_ "golang.org/x/image/webp" // Reads a WebP.
)

// Clear tells what a file shows on a clear background.
type Clear string

const (
	// NotClear is a file with a background of its own.
	NotClear Clear = ""
	// Colored is visible on each chat.
	Colored Clear = "colored"
	// Dark disappears on a dark chat.
	Dark Clear = "dark"
	// Light disappears on a light chat.
	Light Clear = "light"
)

const (
	// maxClearPixels is larger than each sticker, and takes 64 MB at most.
	maxClearPixels = 16_000_000
	// A pixel with less than this alpha is clear, and one with more than twice
	// this alpha is visible. The others are a shadow or a soft edge.
	clearAlpha = 64
	// The luminance of a dark pixel, and of a light one.
	darkest, lightest = 70, 215
	videoTimeout      = 10 * time.Second
)

// oneFilm keeps the other films waiting, because ffmpeg takes a complete
// processor.
var oneFilm = make(chan struct{}, 1)

// CanBeClear tells if a picture of this type can have clear pixels.
func CanBeClear(mediaType string) bool {
	return slices.Contains([]string{"image/png", "image/gif", "image/webp"}, mediaType)
}

// LookClear reads the pixels of a picture. At least one half of the edge is
// clear, or the background is not. A white background is not clear.
func LookClear(data []byte) Clear {
	// The library reads no animated WebP, but the first picture in it. A
	// stranger writes the two sizes, so each one has the limit.
	first := stillWebP(data)
	size, fits := sizeOf(data)
	if _, firstFits := sizeOf(first); !fits || !firstFits {
		return NotClear
	}
	in, _, err := image.Decode(bytes.NewReader(first))
	if err != nil {
		return NotClear
	}
	// The first picture of an animation can be smaller than the animation.
	full := image.NewNRGBA(size)
	draw.Draw(full, in.Bounds(), in, in.Bounds().Min, draw.Src)
	if !clearEdge(full) {
		return NotClear
	}
	return shade(full)
}

// LookFilm reads the first picture of a WebM film in the same way.
func LookFilm(ctx context.Context, film []byte) Clear {
	if !hasAlphaTrack(film) {
		return NotClear
	}
	return LookClear(firstFrame(ctx, film))
}

// sizeOf reads the size of a picture, and tells if it is below the limit.
func sizeOf(data []byte) (size image.Rectangle, fits bool) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	fits = err == nil && c.Width > 0 && c.Height > 0 && c.Width <= maxClearPixels/c.Height
	return image.Rect(0, 0, c.Width, c.Height), fits
}

func clearEdge(m *image.NRGBA) bool {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	clear, all := 0, 0
	look := func(x, y int) {
		all++
		if m.Pix[m.PixOffset(x, y)+3] < clearAlpha {
			clear++
		}
	}
	for x := range w {
		look(x, 0)
		look(x, h-1)
	}
	for y := range h {
		look(0, y)
		look(w-1, y)
	}
	return clear*2 >= all
}

// shade tells if nine of ten visible pixels are dark, or light.
func shade(m *image.NRGBA) Clear {
	dark, light, all := 0, 0, 0
	for i := 0; i < len(m.Pix); i += 4 {
		if m.Pix[i+3] <= 2*clearAlpha {
			continue
		}
		all++
		switch luminance := (299*int(m.Pix[i]) + 587*int(m.Pix[i+1]) + 114*int(m.Pix[i+2])) / 1000; {
		case luminance <= darkest:
			dark++
		case luminance >= lightest:
			light++
		}
	}
	switch {
	case all == 0:
		return NotClear // The user must see that a picture is there.
	case dark*10 >= all*9:
		return Dark
	case light*10 >= all*9:
		return Light
	}
	return Colored
}

// hasAlphaTrack finds the field AlphaMode in the head of a WebM film.
func hasAlphaTrack(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0x1A, 0x45, 0xDF, 0xA3}) &&
		bytes.Contains(data[:min(len(data), 4096)], []byte{0x53, 0xC0, 0x81, 1})
}

// firstFrame returns the first picture of a WebM film as a PNG. Without the
// program ffmpeg, there is none. A stranger can send the film, so ffmpeg reads
// this format only.
func firstFrame(ctx context.Context, film []byte) []byte {
	select {
	case oneFilm <- struct{}{}:
		defer func() { <-oneFilm }()
	case <-ctx.Done():
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, videoTimeout)
	defer cancel()
	// Only this decoder reads the clear pixels.
	decoder := "libvpx-vp9"
	if bytes.Contains(film[:min(len(film), 4096)], []byte("V_VP8")) {
		decoder = "libvpx"
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-protocol_whitelist", "pipe", "-format_whitelist", "matroska,webm", //nolint:gosec // The decoder is one of two texts.
		"-c:v", decoder, "-i", "pipe:0", "-frames:v", "1", "-pix_fmt", "rgba", "-c:v", "png", "-f", "image2pipe", "pipe:1")
	cmd.Stdin = bytes.NewReader(film)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		slog.Warn("a film keeps its background, because Tutti cannot read its pixels", "problem", err)
	}
	return out
}

// stillWebP returns the first picture of an animated WebP as a WebP of its
// own. Each other file stays as it is.
// https://developers.google.com/speed/webp/docs/riff_container
func stillWebP(data []byte) []byte {
	const (
		riffHead, chunkHead, frameHead, name = 12, 8, 16, 4
		alpha                                = 0x10
	)
	if len(data) < riffHead || string(data[:4]) != "RIFF" || string(data[8:riffHead]) != "WEBP" {
		return data
	}
	for rest := data[riffHead:]; len(rest) >= chunkHead; {
		size := int(binary.LittleEndian.Uint32(rest[name:]))
		body := rest[chunkHead:]
		if size > len(body) {
			return data
		}
		if string(rest[:name]) == "ANMF" && size >= frameHead+name {
			// The size of the picture comes after its place, in the same form as in VP8X.
			head := append([]byte{alpha, 0, 0, 0}, body[6:12]...)
			picture := body[frameHead:size]
			if string(picture[:name]) != "ALPH" {
				head[0] = 0
			}
			return webp(chunk("VP8X", head), picture)
		}
		rest = body[min(len(body), size+size%2):]
	}
	return data
}

func webp(chunks ...[]byte) []byte {
	return chunk("RIFF", append([]byte("WEBP"), bytes.Join(chunks, nil)...))
}

func chunk(name string, body []byte) []byte {
	return append(binary.LittleEndian.AppendUint32([]byte(name), uint32(len(body))), body...) //nolint:gosec // A file has 25 MB at most.
}
