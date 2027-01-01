// Package llm calls an endpoint that has the OpenAI chat completions format.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/core"
)

// Settings selects the endpoint and the model.
type Settings struct {
	// Name is what the user calls the model.
	Name    string
	BaseURL string
	Model   string
	APIKey  string
	// Transport limits the places that the hub can reach. Nil permits all.
	Transport http.RoundTripper
}

// CheckURL returns an error when s is not an endpoint that is safe for a key.
func CheckURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("the endpoint must be a full address, such as https://api.example.com/v1")
	}
	if u.User != nil || u.RawQuery != "" {
		return errors.New("the endpoint must not contain a password or a query")
	}
	return nil
}

func (s Settings) client() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Minute, Transport: s.Transport,
		// A redirect can send the messages to a host that the user did not select.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Problem is an error of the endpoint. Plain tells it to a person who does not
// know the endpoint.
type Problem struct {
	Plain string
	// Status is the HTTP status of the refusal, or 0.
	Status int
	error
}

func (p Problem) Unwrap() error { return p.error }

func problem(plain, format string, args ...any) error {
	return Problem{plain, 0, fmt.Errorf(format, args...)}
}

const notReadable = "The model gave an answer that Tutti cannot read"

// refused tells why an endpoint gives no answer.
func refused(status int) string {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "The model refused the key"
	case status == http.StatusNotFound:
		return "The model does not exist at its address"
	case status == http.StatusTooManyRequests:
		return "The model got too many requests"
	case status >= http.StatusInternalServerError:
		return "The model has a problem now"
	}
	return "The model refused the request"
}

type message struct {
	Role string `json:"role"`
	// A text, or a list of parts.
	Content any `json:"content"`
}

// Part is a text or a picture of a prompt.
type Part struct {
	Text string
	JPEG []byte
}

// Complete sends one system prompt and one user prompt, and returns the text. A
// model never gets a position on the map, also when a message has it as a text.
func Complete(ctx context.Context, s Settings, system, user string) (string, error) {
	return complete(ctx, s, system, core.HidePlaces(user))
}

// Ask is Complete with pictures. The model must be able to see.
func Ask(ctx context.Context, s Settings, system string, parts []Part) (string, error) {
	if len(parts) == 1 && parts[0].JPEG == nil { // Some models cannot read a list.
		return Complete(ctx, s, system, parts[0].Text)
	}
	list := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		if p.JPEG != nil {
			address := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(p.JPEG)
			list = append(list, map[string]any{"type": "image_url", "image_url": map[string]string{"url": address}})
		} else {
			list = append(list, map[string]any{"type": "text", "text": core.HidePlaces(p.Text)})
		}
	}
	return complete(ctx, s, system, list)
}

func complete(ctx context.Context, s Settings, system string, user any) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model":    s.Model,
		"messages": []message{{"system", system}, {"user", user}},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(s.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.APIKey)
	}
	raw, err := s.do(req)
	if err != nil {
		return "", err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", problem(notReadable, "the LLM answer is not valid: %w", err)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", problem(notReadable, "the LLM answer is empty")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

func (s Settings) do(req *http.Request) ([]byte, error) {
	res, err := s.client().Do(req) //nolint:gosec // The user selects the address, and Transport limits it.
	if err != nil {
		return nil, problem("The model does not answer", "the LLM endpoint does not answer: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, problem("The model does not answer", "read the LLM answer: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, Problem{refused(res.StatusCode), res.StatusCode, fmt.Errorf("the LLM endpoint returned %s: %.300s", res.Status, raw)}
	}
	return raw, nil
}

// Models returns the names of the models that the endpoint has, in the order
// of the alphabet.
func Models(ctx context.Context, s Settings) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	address := strings.TrimRight(s.BaseURL, "/") + "/models"
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	// The list of Claude models does not have the OpenAI format for its key,
	// and gives only 20 models without a limit.
	claude := u.Hostname() == "api.anthropic.com"
	if claude {
		address += "?limit=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	switch {
	case claude:
		req.Header.Set("X-Api-Key", s.APIKey)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	case s.APIKey != "":
		req.Header.Set("Authorization", "Bearer "+s.APIKey)
	}
	raw, err := s.do(req)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("the list of models is not valid: %w", err)
	}
	var names []string
	for _, m := range out.Data {
		if m.ID != "" {
			names = append(names, m.ID)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("the endpoint gives no list of models")
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}
