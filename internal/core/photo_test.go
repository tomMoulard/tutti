package core

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// photo builds a JPEG file with its rotation and its place.
func photo(order binary.AppendByteOrder, start string) []byte {
	entry := func(b []byte, tag, kind uint16, count, value uint32) []byte {
		b = order.AppendUint16(order.AppendUint16(b, tag), kind)
		return order.AppendUint32(order.AppendUint32(b, count), value)
	}
	tiff := order.AppendUint32(order.AppendUint16([]byte(start), 42), 8)
	tiff = order.AppendUint16(tiff, 2)
	tiff = entry(tiff, 0x0112, 3, 1, 6)
	tiff = entry(tiff, 0x8825, 4, 1, 38)
	tiff = order.AppendUint32(tiff, 0)
	tiff = order.AppendUint16(tiff, 2) // At 38.
	tiff = entry(tiff, 1, 2, 2, 0x4E)
	tiff = entry(tiff, 2, 5, 3, 68)
	tiff = order.AppendUint32(tiff, 0)
	tiff = append(tiff, "48.8566 2.3522 in Paris."...) // At 68, 24 bytes.
	return jpeg(append([]byte("Exif\x00\x00"), tiff...))
}

func jpeg(parts ...[]byte) []byte {
	out := []byte{0xFF, 0xD8}
	for _, p := range parts {
		out = binary.BigEndian.AppendUint16(append(out, 0xFF, 0xE1), uint16(len(p)+2)) //nolint:gosec // A small test.
		out = append(out, p...)
	}
	return append(out, 0xFF, 0xDA, 0, 4, 1, 2, 'p', 'i', 'x')
}

func TestWithoutPlace(t *testing.T) {
	t.Parallel()
	for name, in := range map[string][]byte{
		"little": photo(binary.LittleEndian, "II"), "big": photo(binary.BigEndian, "MM"),
		"text": jpeg([]byte("http://ns.adobe.com/xap/1.0/\x00<x exif:GPSLatitude='48.8566' in='Paris'/>")),
	} {
		before := bytes.Clone(in)
		out := WithoutPlace(in)
		if !bytes.Equal(in, before) {
			t.Errorf("%s: the original changed", name)
		}
		if len(out) != len(in) || bytes.Contains(out, []byte("48.8566")) || bytes.Contains(out, []byte("Paris")) {
			t.Errorf("%s: the place is still there: %q", name, out)
		}
		if !bytes.HasSuffix(out, []byte("pix")) {
			t.Errorf("%s: the picture changed", name)
		}
		if name == "little" && !bytes.Contains(out, []byte{0x12, 0x01, 3, 0, 1, 0, 0, 0, 6}) {
			t.Error("the rotation is not there")
		}
	}
	whole := photo(binary.LittleEndian, "II")
	for n := range whole { // A damaged file must not stop the hub.
		WithoutPlace(whole[:n])
		bad := bytes.Clone(whole)
		bad[n] = 0xFF
		WithoutPlace(bad)
	}
	for _, same := range [][]byte{nil, []byte("a text"), jpeg(), jpeg([]byte("Exif\x00\x00II"))} {
		if out := WithoutPlace(same); !bytes.Equal(out, same) {
			t.Errorf("%q became %q", same, out)
		}
	}
}
