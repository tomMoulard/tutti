package core

import (
	"testing"
)

func TestPickPhoto(t *testing.T) {
	t.Parallel()
	slack := PhotoSource{ID: "1", Network: "slack", Photo: "s"}
	whatsapp := PhotoSource{ID: "2", Network: "whatsapp", Photo: "w"}
	second := PhotoSource{ID: "3", Network: "whatsapp", Photo: "w2"}
	contacts := PhotoSource{ID: ContactsPhoto, Photo: "c"}
	for name, x := range map[string]struct {
		sources []PhotoSource
		choice  *PhotoChoice
		photo   string
		id      string
		follows bool
		count   int
	}{
		"nothing":                 {nil, nil, "", "", true, 0},
		"address book first":      {[]PhotoSource{slack, whatsapp, contacts}, nil, "c", ContactsPhoto, true, 3},
		"order of the networks":   {[]PhotoSource{slack, second, whatsapp}, nil, "w", "2", true, 3},
		"initials":                {[]PhotoSource{slack}, &PhotoChoice{}, "", "", false, 1},
		"follows":                 {[]PhotoSource{whatsapp, slack}, &PhotoChoice{Follows: "1"}, "s", "1", true, 2},
		"follows one that is off": {[]PhotoSource{whatsapp}, &PhotoChoice{Follows: "1"}, "w", "2", true, 1},
		"follows the only one":    {nil, &PhotoChoice{Follows: "1"}, "", "", true, 0},
		"keeps the present one":   {[]PhotoSource{whatsapp, slack}, &PhotoChoice{Photo: "s"}, "s", "1", false, 2},
		"keeps an old one":        {[]PhotoSource{whatsapp}, &PhotoChoice{Photo: "old"}, "old", OwnPhoto, false, 2},
	} {
		picked, all, follows := PickPhoto(x.sources, x.choice)
		if picked.Photo != x.photo || picked.ID != x.id || follows != x.follows || len(all) != x.count {
			t.Errorf("%s: %+v, %v, %v", name, picked, all, follows)
		}
	}
}
