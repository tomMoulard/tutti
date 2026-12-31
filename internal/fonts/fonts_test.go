package fonts

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type answers func(r *http.Request) (int, string)

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := a(r)
	if status == 0 {
		return nil, errors.New("no connection")
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestCatalog(t *testing.T) {
	t.Parallel()
	kinds := map[string]int{}
	for _, f := range All {
		kinds[f.Kind]++
		if f.Name == "" || f.weights[0] < 100 {
			t.Errorf("font = %+v", f)
		}
	}
	for _, kind := range []string{"sans", "serif", "mono", "hand", "display"} {
		if kinds[kind] == 0 {
			t.Errorf("no font is %s", kind)
		}
	}
}

func TestFileIsAskedOneTime(t *testing.T) {
	t.Parallel()
	var asked []string
	l := New(filepath.Join(t.TempDir(), "fonts"))
	l.client.Transport = answers(func(r *http.Request) (int, string) {
		asked = append(asked, r.URL.String())
		if r.URL.Host == "fonts.googleapis.com" {
			return http.StatusOK, "src: url(https://fonts.gstatic.com/s/a.ttf) format('truetype')"
		}
		return http.StatusOK, "font"
	})
	for range 2 {
		for _, cut := range []string{"regular", "bold", "sample"} {
			if data, err := l.File(t.Context(), "Lato", cut); string(data) != "font" || err != nil {
				t.Errorf("%s = %q, %v", cut, data, err)
			}
		}
	}
	want := []string{
		"https://fonts.googleapis.com/css?family=Lato%3A400", "https://fonts.gstatic.com/s/a.ttf",
		"https://fonts.googleapis.com/css?family=Lato%3A700", "https://fonts.gstatic.com/s/a.ttf",
		"https://fonts.googleapis.com/css?family=Lato%3A400&text=Lato", "https://fonts.gstatic.com/s/a.ttf",
	}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked %q", asked)
	}
	for name, cut := range map[string]string{"Pacifico": "bold", "Lato": "italic", "../Lato": "regular"} {
		if _, err := l.File(t.Context(), name, cut); !errors.Is(err, ErrUnknown) && !errors.Is(err, ErrNoBold) {
			t.Errorf("%s %s = %v", name, cut, err)
		}
	}
}

func TestProblemsOfGoogle(t *testing.T) {
	t.Parallel()
	sheet := "url(https://fonts.gstatic.com/s/a.ttf)"
	for want, answer := range map[string]answers{
		"no connection": func(*http.Request) (int, string) { return 0, "" },
		"the answer is": func(*http.Request) (int, string) { return http.StatusBadRequest, "" },
		"has no font":   func(*http.Request) (int, string) { return http.StatusOK, "url(https://example.com/a.ttf)" },
		"is too large": func(r *http.Request) (int, string) {
			if strings.HasPrefix(r.URL.Path, "/css") {
				return http.StatusOK, sheet
			}
			return http.StatusOK, strings.Repeat("x", maxBytes+1)
		},
	} {
		l := New(t.TempDir())
		l.client.Transport = answer
		if _, err := l.File(t.Context(), "Lato", "regular"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestFolderWithAProblem(t *testing.T) {
	t.Parallel()
	place := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(place, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Simulated(place).File(t.Context(), "Lato", "regular"); err == nil {
		t.Error("a file is no folder")
	}
}
