package hub_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/speech"
)

func TestSpeechFiles(t *testing.T) {
	t.Parallel()
	publisher := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a pack")
	}))
	defer publisher.Close()
	e := Start(t)
	sum := sha256.Sum256([]byte("a pack"))
	e.Speech = speech.New(t.TempDir(), []speech.File{
		{Name: "fr-de", Languages: []string{"fr", "de"}, Bytes: 6, URL: publisher.URL, Sum: hex.EncodeToString(sum[:])},
		{Name: "changed", Bytes: 6, URL: publisher.URL, Sum: "old"},
	})
	e.Restart()
	files := Must(e.ListSpeechFiles(t.Context(), &v1.ListSpeechFilesRequest{}))(t).Files
	if len(files) != 2 || files[0].Name != "fr-de" || len(files[0].Languages) != 2 || files[0].Bytes != 6 {
		t.Errorf("files = %v", files)
	}
	for name, want := range map[string]struct {
		status int
		body   string
	}{
		"fr-de":   {http.StatusOK, "a pack"},
		"changed": {http.StatusBadGateway, "the hub cannot get the file changed: its checksum is wrong\n"},
		"other":   {http.StatusNotFound, "Tutti has no such language pack\n"},
	} {
		req := Must(http.NewRequestWithContext(t.Context(), http.MethodGet, e.URL+"/speech/"+name, nil))(t)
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
