package core

import "strings"

// SaveFiles tells which files the hub gets before the user opens them.
type SaveFiles int

// The zero value is "never" in the settings, and "the same" elsewhere.
const (
	SaveSame SaveFiles = iota
	SaveNever
	SavePhotos
	SaveAll
)

// maxSaved is the size of the largest file that arrives by itself.
const maxSaved = 10 << 20

// SavesFile tells if the hub gets a file by itself. A chat wins over a network,
// and a network wins over the settings. Some networks do not tell the size of a
// file. Then only a photo arrives by itself, because it is not large.
func SavesFile(mediaType string, size int64, settings, network, chat SaveFiles) bool {
	photo := strings.HasPrefix(mediaType, "image/")
	if size > maxSaved || size <= 0 && !photo {
		return false
	}
	for _, s := range []SaveFiles{chat, network, settings} {
		if s != SaveSame {
			return s == SaveAll || s == SavePhotos && photo
		}
	}
	return false
}

// CameraTypes are the photos of a camera. A sticker and a moving picture do not
// go to the photos of a phone.
var CameraTypes = []string{"image/jpeg", "image/png", "image/heic", "image/heif", "image/avif"}

// Roll has the options for the photos of a phone. Nil means "the same".
type Roll struct {
	Settings      bool
	Network, Chat *bool
	// Hidden is true for a hidden chat, and Open when these chats save too.
	Hidden, Open bool
}

// Saves tells if a photo goes to the photos of a phone. A picture of an email is
// often a logo, so it stays in Tutti. Other apps see the photos of a phone, so
// a hidden chat needs its own option.
func (r Roll) Saves(network string) bool {
	if IsMail(network) || r.Hidden && !r.Open {
		return false
	}
	if r.Chat != nil {
		return *r.Chat
	}
	if r.Hidden {
		return true
	}
	if r.Network != nil {
		return *r.Network
	}
	return r.Settings
}
