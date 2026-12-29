package core_test

import (
	"testing"

	"github.com/tomMoulard/tutti/internal/core"
)

func TestPickPhoto(t *testing.T) {
	t.Parallel()
	slack := core.PhotoSource{ID: "1", Network: "slack", Photo: "s"}
	whatsapp := core.PhotoSource{ID: "2", Network: "whatsapp", Photo: "w"}
	second := core.PhotoSource{ID: "3", Network: "whatsapp", Photo: "w2"}
	contacts := core.PhotoSource{ID: core.ContactsPhoto, Photo: "c"}
	for name, x := range map[string]struct {
		sources []core.PhotoSource
		choice  *core.PhotoChoice
		photo   string
		id      string
		follows bool
		count   int
	}{
		"nothing":                 {nil, nil, "", "", true, 0},
		"address book first":      {[]core.PhotoSource{slack, whatsapp, contacts}, nil, "c", core.ContactsPhoto, true, 3},
		"order of the networks":   {[]core.PhotoSource{slack, second, whatsapp}, nil, "w", "2", true, 3},
		"initials":                {[]core.PhotoSource{slack}, &core.PhotoChoice{}, "", "", false, 1},
		"follows":                 {[]core.PhotoSource{whatsapp, slack}, &core.PhotoChoice{Follows: "1"}, "s", "1", true, 2},
		"follows one that is off": {[]core.PhotoSource{whatsapp}, &core.PhotoChoice{Follows: "1"}, "w", "2", true, 1},
		"follows the only one":    {nil, &core.PhotoChoice{Follows: "1"}, "", "", true, 0},
		"keeps the present one":   {[]core.PhotoSource{whatsapp, slack}, &core.PhotoChoice{Photo: "s"}, "s", "1", false, 2},
		"keeps an old one":        {[]core.PhotoSource{whatsapp}, &core.PhotoChoice{Photo: "old"}, "old", core.OwnPhoto, false, 2},
	} {
		picked, all, follows := core.PickPhoto(x.sources, x.choice)
		if picked.Photo != x.photo || picked.ID != x.id || follows != x.follows || len(all) != x.count {
			t.Errorf("%s: %+v, %v, %v", name, picked, all, follows)
		}
	}
}
