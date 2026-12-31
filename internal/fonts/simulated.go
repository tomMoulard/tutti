package fonts

import (
	"bytes"
	_ "embed"
	"io"
	"net/http"
	"strings"
)

// simulated.ttf has the Latin letters of Caveat, which is easy to see in a test.
// Copyright 2014 The Caveat Project Authors, with the SIL Open Font License 1.1.
//
//go:embed simulated.ttf
var simulated []byte

// Simulated returns a library that never uses the internet. All its fonts look
// the same.
func Simulated(folder string) *Library {
	l := New(folder)
	l.client.Transport = google{}
	return l
}

type google struct{}

func (google) RoundTrip(r *http.Request) (*http.Response, error) {
	body := simulated
	if strings.HasPrefix(r.URL.Path, "/css") {
		body = []byte("@font-face { src: url(https://fonts.gstatic.com/simulated.ttf) }")
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}
