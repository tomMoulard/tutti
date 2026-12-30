package core

import "testing"

func TestSavesFile(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		name                    string
		mediaType               string
		size                    int64
		settings, network, chat SaveFiles
		want                    bool
	}{
		{"the start", "image/png", mb, SaveSame, SaveSame, SaveSame, false},
		{"never", "image/png", mb, SaveNever, SaveSame, SaveSame, false},
		{"a photo", "image/png", mb, SavePhotos, SaveSame, SaveSame, true},
		{"photos only", "application/pdf", mb, SavePhotos, SaveSame, SaveSame, false},
		{"all", "application/pdf", mb, SaveAll, SaveSame, SaveSame, true},
		{"the network wins", "application/pdf", mb, SaveAll, SavePhotos, SaveSame, false},
		{"the chat wins", "application/pdf", mb, SaveNever, SavePhotos, SaveAll, true},
		{"the chat refuses", "image/png", mb, SaveAll, SaveAll, SaveNever, false},
		{"10 MB", "video/mp4", 10 * mb, SaveAll, SaveSame, SaveSame, true},
		{"more than 10 MB", "image/png", 10*mb + 1, SaveAll, SaveSame, SaveSame, false},
		{"a photo without a size", "image/jpeg", 0, SaveAll, SaveSame, SaveSame, true},
		{"a file without a size", "video/mp4", 0, SaveAll, SaveSame, SaveSame, false},
	} {
		if got := SavesFile(c.mediaType, c.size, c.settings, c.network, c.chat); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestRoll(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name    string
		network string
		roll    Roll
		want    bool
	}{
		{"the start", "whatsapp", Roll{}, false},
		{"everywhere", "whatsapp", Roll{Settings: true}, true},
		{"the network refuses", "whatsapp", Roll{Settings: true, Network: &no}, false},
		{"the network saves", "whatsapp", Roll{Network: &yes}, true},
		{"the chat refuses", "whatsapp", Roll{Settings: true, Network: &yes, Chat: &no}, false},
		{"the chat saves", "whatsapp", Roll{Network: &no, Chat: &yes}, true},
		{"an email", "email", Roll{Settings: true, Chat: &yes}, false},
		{"a hidden chat", "whatsapp", Roll{Settings: true, Chat: &yes, Hidden: true}, false},
		{"a hidden chat with its option", "whatsapp", Roll{Hidden: true, Open: true}, true},
		{"a hidden chat that refuses", "whatsapp", Roll{Settings: true, Chat: &no, Hidden: true, Open: true}, false},
	} {
		if got := c.roll.Saves(c.network); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
