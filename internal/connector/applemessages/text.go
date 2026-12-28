package applemessages

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// object is the mark of a file in the text.
const object = "\ufffc"

// textOf returns the text of a message. Newer versions of macOS keep it only
// in an archive of Apple, where it is the first string.
func textOf(text string, archive []byte) string {
	if text == "" {
		text = unarchive(archive)
	}
	return strings.TrimSpace(strings.ReplaceAll(text, object, ""))
}

// unarchive reads the first string of a "typedstream" archive: the name of the
// class, five bytes, the length, and the text.
func unarchive(b []byte) string {
	_, b, ok := bytes.Cut(b, []byte("NSString"))
	if !ok || len(b) < 6 {
		return ""
	}
	n, b := int(b[5]), b[6:]
	switch {
	case n == 0x81 && len(b) >= 2:
		n, b = int(binary.LittleEndian.Uint16(b)), b[2:]
	case n == 0x82 && len(b) >= 4:
		n, b = int(binary.LittleEndian.Uint32(b)), b[4:]
	}
	if n > len(b) {
		return ""
	}
	return strings.ToValidUTF8(string(b[:n]), "")
}

var tapbacks = []string{"❤️", "👍", "👎", "😂", "‼️", "❓"}

// tapback returns the emoji of a reaction. The kind is 2000 and more to add
// it, and 3000 and more to remove it.
func tapback(kind int, custom string) (emoji string, removed, ok bool) {
	if kind < 2000 || kind >= 4000 {
		return "", false, false
	}
	removed = kind >= 3000
	switch n := kind % 1000; {
	case n < len(tapbacks):
		return tapbacks[n], removed, true
	case n == 6 && custom != "":
		return custom, removed, true
	}
	return "", removed, false // For example a sticker.
}
