package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/internal/connector"
)

// question is a fake question of LinkedIn. Only the code 123456 is right.
type question struct {
	kind linkedingo.PasswordCheckpointKind
}

func (q question) Kind() linkedingo.PasswordCheckpointKind { return q.kind }

func (q question) SubmitCode(_ context.Context, code string) (*linkedingo.PasswordLoginSession, error) {
	if code != "123456" {
		return nil, asked{q, &linkedingo.PasswordLoginError{Kind: linkedingo.PasswordLoginRejected}}
	}
	return &linkedingo.PasswordLoginSession{}, nil
}

func (question) WaitForApp(context.Context) (*linkedingo.PasswordLoginSession, error) {
	return &linkedingo.PasswordLoginSession{}, nil
}

// asked is an error of the library with a question.
type asked struct {
	question
	error
}

func (e asked) Unwrap() error { return e.error }

func doorWith(first error) door {
	return door{
		logIn: func(context.Context, string, string) (*linkedingo.PasswordLoginSession, error) {
			if first != nil {
				return nil, first
			}
			return &linkedingo.PasswordLoginSession{}, nil
		},
		question: func(err error) checkpoint {
			var q asked
			if errors.As(err, &q) {
				return q.question
			}
			return nil
		},
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	refused := func(kind linkedingo.PasswordLoginErrorKind) error { return &linkedingo.PasswordLoginError{Kind: kind} }
	asks := func(kind linkedingo.PasswordCheckpointKind) error {
		return asked{question{kind}, refused(linkedingo.PasswordLoginChallenge)}
	}
	for name, c := range map[string]struct {
		first error
		codes []string
		steps string
		want  string
	}{
		"no question":           {},
		"a code by email":       {first: asks(linkedingo.PasswordCheckpointEmail), codes: []string{"123456"}, steps: "code: LinkedIn sent a code of 6 digits to your email address. Enter it here."},
		"a wrong code":          {first: asks(linkedingo.PasswordCheckpointTOTP), codes: []string{"1", "123456"}, steps: "code: LinkedIn did not accept this code. Enter the code"},
		"the app":               {first: asks(linkedingo.PasswordCheckpointApp), codes: []string{""}, steps: "confirm: Open the LinkedIn app"},
		"a wrong password":      {first: refused(linkedingo.PasswordLoginRejected), want: "refused the email address or the password"},
		"too many logins":       {first: refused(linkedingo.PasswordLoginRateLimited), want: "try again later"},
		"a change of the pages": {first: refused(linkedingo.PasswordLoginBadResponse), want: "use the login of your browser"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps, codes := "", c.codes
			_, err := doorWith(c.first).enter(t.Context(), "ada@example.com", "secret", func(_ context.Context, s connector.Step) (string, error) {
				steps += string(s.Kind) + ": " + s.Help + "\n"
				code := codes[0]
				codes = codes[1:]
				return code, nil
			})
			if (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Errorf("error = %v", err)
			}
			if !strings.Contains(steps, c.steps) || len(codes) != 0 {
				t.Errorf("steps = %s, codes left = %v", steps, codes)
			}
		})
	}
}

func TestSignInEndsWithTheWindow(t *testing.T) {
	t.Parallel()
	for _, kind := range []linkedingo.PasswordCheckpointKind{linkedingo.PasswordCheckpointSMS, linkedingo.PasswordCheckpointApp} {
		ctx, cancel := context.WithCancel(t.Context())
		first := asked{question{kind}, &linkedingo.PasswordLoginError{Kind: linkedingo.PasswordLoginChallenge}}
		_, err := doorWith(first).enter(ctx, "ada@example.com", "secret", func(ctx context.Context, _ connector.Step) (string, error) {
			cancel()
			return "", ctx.Err()
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: error = %v", kind, err)
		}
	}
}

func TestSignInThenConnect(t *testing.T) {
	t.Parallel()
	p, err := signIn(doorWith(&linkedingo.PasswordLoginError{Kind: linkedingo.PasswordLoginRejected}), "ada@example.com", "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Next(t.Context(), connector.Step{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("a wrong password = %v", err)
	}
	if questionOf(errors.New("offline")) != nil || questionOf(&linkedingo.PasswordLoginError{}) != nil {
		t.Error("an error without a question has one")
	}
	if newDoor().logIn == nil {
		t.Error("the door has no login")
	}
}
