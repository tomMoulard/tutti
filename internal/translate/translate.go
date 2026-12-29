// Package translate uses a LibreTranslate server. It is free, and it runs on the
// computer of Tutti, so a message stays there. The server has the AGPL license,
// so it is a separate process.
package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// codes has the languages that compose.live.yaml loads. The list of the client in
// languages.ts is the same.
var codes = map[string]string{
	"English": "en", "French": "fr", "German": "de", "Spanish": "es", "Italian": "it", "Portuguese": "pt", "Dutch": "nl",
	"Chinese": "zh-Hans", "Japanese": "ja", "Korean": "ko", "Russian": "ru", "Ukrainian": "uk", "Arabic": "ar", "Polish": "pl", "Turkish": "tr",
}

// Known tells if the user can select a language.
func Known(name string) bool { return codes[name] != "" }

// FromHeader returns the first language of an Accept-Language header, for
// example French for "fr-CH, en;q=0.8". It is empty for an unknown language.
func FromHeader(accept string) string {
	first, _, _ := strings.Cut(accept, ",")
	first, _, _ = strings.Cut(first, ";")
	first, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(first)), "-")
	for name, code := range codes {
		if short, _, _ := strings.Cut(code, "-"); short == first {
			return name
		}
	}
	return ""
}

// The server gives 0 for a language that it does not have, and 45 for a very
// short text in a language that it has.
const minConfidence = 40

// ErrUnknown means that the server does not know the language of the text. It
// answers with a wrong text then.
var ErrUnknown = errors.New("the free translation does not know the language of this message")

var client = &http.Client{Timeout: time.Minute}

// Translate returns the text in the language to, and the name of the language
// that the text has.
func Translate(ctx context.Context, server, text, to string) (body, from string, err error) {
	code := codes[to]
	if code == "" {
		return "", "", fmt.Errorf("the free translation does not have the language %s", to)
	}
	in, err := json.Marshal(map[string]string{"q": text, "source": "auto", "target": code, "format": "text"})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(server, "/")+"/translate", bytes.NewReader(in))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("the free translation does not answer. After its first start, it loads the languages for some minutes: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", "", fmt.Errorf("read the translation: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("the free translation returned %s: %.300s", res.Status, raw)
	}
	var out struct {
		TranslatedText   string `json:"translatedText"`
		DetectedLanguage struct {
			Confidence float64 `json:"confidence"`
			Language   string  `json:"language"`
		} `json:"detectedLanguage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", fmt.Errorf("the translation is not valid: %w", err)
	}
	for name, c := range codes {
		if c == out.DetectedLanguage.Language && out.DetectedLanguage.Confidence >= minConfidence {
			return strings.TrimSpace(out.TranslatedText), name, nil
		}
	}
	return "", "", ErrUnknown
}
