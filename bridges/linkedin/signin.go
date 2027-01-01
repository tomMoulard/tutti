package main

import (
	"context"
	"errors"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/internal/connector"
)

// checkpoint is a question of LinkedIn after the password.
type checkpoint interface {
	Kind() linkedingo.PasswordCheckpointKind
	SubmitCode(ctx context.Context, code string) (*linkedingo.PasswordLoginSession, error)
	WaitForApp(ctx context.Context) (*linkedingo.PasswordLoginSession, error)
}

// door is the login of LinkedIn with an email address and a password.
type door struct {
	logIn func(ctx context.Context, address, password string) (*linkedingo.PasswordLoginSession, error)
	// question returns the question of LinkedIn in an error, or nil.
	question func(error) checkpoint
}

func newDoor() door {
	return door{linkedingo.NewPasswordLoginClient(nil).Login, questionOf}
}

func questionOf(err error) checkpoint {
	var refused *linkedingo.PasswordLoginError
	if errors.As(err, &refused) && refused.Checkpoint() != nil {
		return refused.Checkpoint()
	}
	return nil
}

var codeHelp = map[linkedingo.PasswordCheckpointKind]string{
	linkedingo.PasswordCheckpointEmail: "LinkedIn sent a code of 6 digits to your email address. Enter it here.",
	linkedingo.PasswordCheckpointSMS:   "LinkedIn sent a code of 6 digits to your phone. Enter it here.",
	linkedingo.PasswordCheckpointTOTP:  "Enter the code of 6 digits that your authenticator app shows for LinkedIn.",
}

// enter logs in, and lets the user answer each question of LinkedIn. Nobody
// keeps the password.
func (d door) enter(ctx context.Context, address, password string, ask connector.Ask) (session, error) {
	now, err := d.logIn(ctx, address, password)
	for err != nil {
		q := d.question(err)
		if q == nil {
			return session{}, refusal(err)
		}
		if now, err = answer(ctx, q, linkedingo.IsPasswordLoginError(err, linkedingo.PasswordLoginRejected), ask); ctx.Err() != nil {
			return session{}, ctx.Err()
		}
	}
	return session{Cookies: now.Cookies, Browser: now.BrowserHeaders}, nil
}

func answer(ctx context.Context, q checkpoint, wrong bool, ask connector.Ask) (*linkedingo.PasswordLoginSession, error) {
	if q.Kind() == linkedingo.PasswordCheckpointApp {
		if _, err := ask(ctx, connector.Step{Kind: connector.StepConfirm, Text: "LinkedIn", Help: "Open the LinkedIn app on your phone, and approve this login there."}); err != nil {
			return nil, err
		}
		return q.WaitForApp(ctx)
	}
	help := codeHelp[q.Kind()]
	if wrong {
		help = "LinkedIn did not accept this code. " + help
	}
	code, err := ask(ctx, connector.Step{Kind: connector.StepCode, Help: help})
	if err != nil {
		return nil, err
	}
	return q.SubmitCode(ctx, code)
}

// refusal is the reason of LinkedIn for the user.
func refusal(err error) error {
	switch {
	case linkedingo.IsPasswordLoginError(err, linkedingo.PasswordLoginRejected):
		return errors.New("LinkedIn refused the email address or the password")
	case linkedingo.IsPasswordLoginError(err, linkedingo.PasswordLoginRateLimited):
		return errors.New("LinkedIn wants a pause after many logins: try again later")
	default:
		return errors.New("LinkedIn does not permit this login now: try again later, or use the login of your browser")
	}
}
