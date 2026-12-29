package translate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		status           int
		answer, to       string
		body, from, fail string
	}{
		"french":       {200, `{"detectedLanguage":{"confidence":90,"language":"fr"},"translatedText":" hello "}`, "English", "hello", "French", ""},
		"short":        {200, `{"detectedLanguage":{"confidence":45,"language":"en"},"translatedText":"lol"}`, "French", "lol", "English", ""},
		"chinese":      {200, `{"detectedLanguage":{"confidence":90,"language":"zh-Hans"},"translatedText":"hello"}`, "English", "hello", "Chinese", ""},
		"unknown":      {200, `{"detectedLanguage":{"confidence":0,"language":"en"},"translatedText":"- Oui"}`, "French", "", "", ErrUnknown.Error()},
		"no language":  {200, `{}`, "Klingon", "", "", "Klingon"},
		"not JSON":     {200, `<html>`, "English", "", "", "not valid"},
		"server error": {500, `{"error":"no memory"}`, "English", "", "", "no memory"},
		"cut":          {299, "", "English", "", "", "read the translation"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				in, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/translate" || !strings.Contains(string(in), `"q":"salut \"toi\""`) {
					t.Errorf("request = %s %s", r.URL, in)
				}
				if c.status == 299 {
					w.Header().Set("Content-Length", "10")
				}
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.answer)
			}))
			defer s.Close()
			body, from, err := Translate(t.Context(), s.URL+"/", `salut "toi"`, c.to)
			if body != c.body || from != c.from || (err == nil) != (c.fail == "") || (err != nil && !strings.Contains(err.Error(), c.fail)) {
				t.Errorf("got %q, %q, %v", body, from, err)
			}
		})
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Translate(stopped, "http://127.0.0.1:1", "a", "English"); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped request = %v", err)
	}
	if _, _, err := Translate(t.Context(), "http://%", "a", "English"); err == nil {
		t.Error("a wrong address")
	}
}

func TestFromHeader(t *testing.T) {
	t.Parallel()
	for header, want := range map[string]string{
		"fr-CH, fr;q=0.9, en;q=0.8": "French", "EN": "English", "zh-CN,zh;q=0.9": "Chinese", " de;q=1": "German", "sv,en;q=0.5": "", "*": "", "": "",
	} {
		if got := FromHeader(header); got != want || Known(got) != (want != "") {
			t.Errorf("FromHeader(%q) = %q", header, got)
		}
	}
}
