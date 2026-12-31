package web

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type server func(*http.Request) (*http.Response, error)

func (s server) RoundTrip(r *http.Request) (*http.Response, error) { return s(r) }

func TestGet(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: server(func(r *http.Request) (*http.Response, error) {
		status, err := strconv.Atoi(r.URL.Host)
		if err != nil {
			return nil, err
		}
		var body io.Reader = strings.NewReader(strings.TrimPrefix(r.URL.Path, "/"))
		if r.URL.Path == "/lost" {
			body = io.MultiReader(strings.NewReader("lo"), brokenReader{})
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(body)}, nil
	})}
	for address, want := range map[string]string{"http://200/data": "data", "http://200/data5": "", "http://200/lost": "", "http://404/data": "", "http://broken/data": ""} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := Get(client, r, 4); string(data) != want || (err == nil) != (want != "") {
			t.Errorf("%s = %q, %v", address, data, err)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
