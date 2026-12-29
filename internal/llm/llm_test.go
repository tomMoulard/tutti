package llm

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestCheckURL(t *testing.T) {
	t.Parallel()
	for address, good := range map[string]bool{
		"https://api.example.com/v1": true, "http://localhost:1234": true, "api.example.com": false, "file:///x": false,
		"https://me:secret@example.com": false, "https://example.com?key=1": false,
	} {
		if err := CheckURL(address); (err == nil) != good {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	page := func(path, text string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer key" {
				t.Error("the key is missing")
			}
			_, _ = w.Write([]byte(text))
		})
	}
	page("/good/chat/completions", `{"choices": [{"message": {"content": " Hi "}}]}`)
	page("/good/models", `{"data": [{"id": "b"}, {"id": ""}, {"id": "a"}]}`)
	page("/broken/", "no JSON")
	page("/empty/", "{}")
	// The messages must not go to a different host.
	mux.Handle("/away/", http.RedirectHandler("/good/chat/completions", http.StatusTemporaryRedirect))
	mux.HandleFunc("/short/", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Length", "100") })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	at := func(address string) Settings { return Settings{BaseURL: address, Model: "a", APIKey: "key"} }
	if got, err := Complete(t.Context(), at(s.URL+"/good/"), "x", "y"); err != nil || got != "Hi" {
		t.Errorf("answer = %q, %v", got, err)
	}
	if got, err := Models(t.Context(), at(s.URL+"/good")); err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("models = %v, %v", got, err)
	}
	for path, want := range map[string]string{
		s.URL + "/broken": "not valid", s.URL + "/empty": "", s.URL + "/away": "307", s.URL + "/short": "", "http://127.0.0.1:1": "does not answer", "http://a b": "",
	} {
		if _, err := Complete(t.Context(), at(path), "x", "y"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Complete at %s = %v", path, err)
		}
		if _, err := Models(t.Context(), at(path)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Models at %s = %v", path, err)
		}
	}
}

func TestAsk(t *testing.T) {
	t.Parallel()
	const want = `{"messages":[{"role":"system","content":"x"},{"role":"user","content":[{"text":"look","type":"text"},{"image_url":{"url":"data:image/jpeg;base64,YQ=="},"type":"image_url"}]}],"model":"m"}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err != nil || string(body) != want {
			t.Errorf("body = %s, %v", body, err)
		}
		_, _ = w.Write([]byte(`{"choices": [{"message": {"content": "I see"}}]}`))
	}))
	t.Cleanup(s.Close)
	got, err := Ask(t.Context(), Settings{BaseURL: s.URL, Model: "m"}, "x", []Part{{Text: "look"}, {JPEG: []byte("a")}})
	if err != nil || got != "I see" {
		t.Errorf("answer = %q, %v", got, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The list of the Claude models has a different format for its key.
func TestClaudeModels(t *testing.T) {
	t.Parallel()
	server := roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Api-Key") != "key" || r.Header.Get("Authorization") != "" || r.Header.Get("Anthropic-Version") == "" || r.URL.Query().Get("limit") != "1000" {
			t.Errorf("request = %s %v", r.URL, r.Header)
		}
		w := httptest.NewRecorder()
		_, _ = w.WriteString(`{"data": [{"id": "claude"}]}`)
		return w.Result(), nil
	})
	if got, err := Models(t.Context(), Settings{BaseURL: "https://api.anthropic.com/v1", APIKey: "key", Transport: server}); err != nil || len(got) != 1 {
		t.Errorf("models = %v, %v", got, err)
	}
}
