package core

import (
	"bytes"
	"encoding/binary"
)

// WithoutPlace removes the place from a JPEG photo. All the other information
// stays, for example the rotation. A different file comes back as it is.
func WithoutPlace(photo []byte) []byte {
	if len(photo) < 4 || photo[0] != 0xFF || photo[1] != 0xD8 {
		return photo
	}
	var out []byte // A copy, when there is something to remove.
	for at := 2; at+4 <= len(photo) && photo[at] == 0xFF; {
		kind := photo[at+1]
		size := 2 + int(binary.BigEndian.Uint16(photo[at+2:]))
		if kind == 0xDA || size < 4 || at+size > len(photo) { // The picture starts, or the file is damaged.
			break
		}
		part := photo[at+4 : at+size]
		if kind == 0xE1 {
			if out == nil {
				out = bytes.Clone(photo)
			}
			mine := out[at+4 : at+size]
			if head := []byte("Exif\x00\x00"); bytes.HasPrefix(part, head) {
				clearPlace(mine[len(head):])
			} else if head := []byte("http://ns.adobe.com/xap/1.0/\x00"); bytes.HasPrefix(part, head) && bytes.Contains(part, []byte("GPS")) {
				for i := len(head); i < len(mine); i++ {
					mine[i] = ' ' // This is text, and an empty text is correct.
				}
			}
		}
		at += size
	}
	if out == nil {
		return photo
	}
	return out
}

// clearPlace empties the GPS list of an Exif block, which has the TIFF format.
func clearPlace(b []byte) {
	const gps = 0x8825
	if len(b) < 8 {
		return
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	}
	// entries calls fn for each entry of 12 bytes in the list at a place.
	entries := func(at int, fn func(e []byte)) {
		if at < 8 || at+2 > len(b) {
			return
		}
		for i := range int(order.Uint16(b[at:])) {
			from := at + 2 + 12*i
			if from+12 > len(b) {
				return
			}
			fn(b[from : from+12])
		}
	}
	sizes := []int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8} // The bytes of each type of value.
	entries(int(order.Uint32(b[4:])), func(e []byte) {
		if order.Uint16(e) != gps {
			return
		}
		list := int(order.Uint32(e[8:]))
		entries(list, func(e []byte) {
			kind, count := int(order.Uint16(e[2:])), int(order.Uint32(e[4:]))
			// A value of more than 4 bytes is in a different place.
			if kind < len(sizes) && count <= len(b) && sizes[kind]*count > 4 {
				if from := int(order.Uint32(e[8:])); from <= len(b) {
					clear(b[from:min(len(b), from+sizes[kind]*count)])
				}
			}
			clear(e)
		})
		if list >= 8 && list+2 <= len(b) {
			clear(b[list : list+2])
		}
	})
}
