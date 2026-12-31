package hub_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/ondevice"
)

func TestDeviceFiles(t *testing.T) {
	t.Parallel()
	publisher := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a pack")
	}))
	defer publisher.Close()
	e := Start(t)
	sum := sha256.Sum256([]byte("a pack"))
	e.OnDevice = ondevice.New(t.TempDir(), []ondevice.File{
		{Name: "fr-de", Languages: []string{"fr", "de"}, Bytes: 6, URL: publisher.URL, Sum: hex.EncodeToString(sum[:])},
		{Name: "changed", Bytes: 6, URL: publisher.URL, Sum: "old"},
	}, []ondevice.File{{Name: "model", Languages: []string{"fr", "en"}, Bytes: 6, URL: publisher.URL, Sum: hex.EncodeToString(sum[:])}})
	e.Restart()
	files := Must(e.ListDeviceFiles(t.Context(), &v1.ListDeviceFilesRequest{}))(t)
	if s := files.Speech; len(s) != 2 || s[0].Name != "fr-de" || len(s[0].Languages) != 2 || s[0].Bytes != 6 {
		t.Errorf("speech = %v", s)
	}
	if x := files.Translation; len(x) != 1 || x[0].Name != "model" || !slices.Equal(x[0].Languages, []string{"fr", "en"}) {
		t.Errorf("translation = %v", x)
	}
	for name, want := range map[string]struct {
		status int
		body   string
	}{
		"fr-de":   {http.StatusOK, "a pack"},
		"model":   {http.StatusOK, "a pack"},
		"changed": {http.StatusBadGateway, "the hub cannot get the file changed: its checksum is wrong\n"},
		"other":   {http.StatusNotFound, "Tutti has no such language pack\n"},
	} {
		req := Must(http.NewRequestWithContext(t.Context(), http.MethodGet, e.URL+"/device/"+name, nil))(t)
		res, err := e.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body := Must(io.ReadAll(res.Body))(t)
		_ = res.Body.Close()
		if res.StatusCode != want.status || string(body) != want.body {
			t.Errorf("%s = %d %q", name, res.StatusCode, body)
		}
	}
}
