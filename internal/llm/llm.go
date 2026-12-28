// Package llm calls an endpoint that has the OpenAI chat completions format.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Settings selects the endpoint and the model.
type Settings struct {
	// Name is what the user calls the model.
	Name    string
	BaseURL string
	Model   string
	APIKey  string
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

var client = &http.Client{
	Timeout: 2 * time.Minute,
	// A redirect can send the messages to a host that the user did not select.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Complete sends one system prompt and one user prompt, and returns the text.
func Complete(ctx context.Context, s Settings, system, user string) (string, error) {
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
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("the LLM endpoint does not answer: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read the LLM answer: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the LLM endpoint returned %s: %.300s", res.Status, raw)
	}
	var out struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("the LLM answer is not valid: %w", err)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("the LLM answer is empty")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}
