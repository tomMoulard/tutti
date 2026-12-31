package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/webpage"
)

const (
	webhookQueue = "webhook"
	webhookTries = 5
	maxWebhooks  = 10
	maxAddress   = 2000
)

// webhookEvent is what a program on the internet gets. It has no text and no
// name: the program asks the API for them, with its own login.
type webhookEvent struct {
	// ID is the same for each try, so that the program can drop a repetition.
	ID        string    `json:"id"`
	Event     string    `json:"event"`
	At        time.Time `json:"at"`
	Network   string    `json:"network,omitempty"`
	MessageID string    `json:"message_id"`
	PersonID  string    `json:"person_id,omitempty"`
	TeamID    string    `json:"team_id,omitempty"`
}

type webhookArgs struct {
	WebhookID string       `json:"webhook_id"`
	Event     webhookEvent `json:"event"`
}

func (webhookArgs) Kind() string { return "webhook" }

// tellWebhooks gives an event to each webhook. A hidden chat and a space that
// asks for the passkey tell nothing.
func (h *Hub) tellWebhooks(ctx context.Context, tx pgx.Tx, e webhookEvent, accountID string) error {
	ctx = onTx(ctx, tx)
	hooks, err := h.q.ListWebhooks(ctx, h.ownerID)
	if err != nil || len(hooks) == 0 {
		return err
	}
	hidden, err := h.allHidden(ctx)
	if err != nil || hidden[e.PersonID] || hidden[e.TeamID] {
		return err
	}
	locked, err := h.closedIn(ctx, everything, false)
	if err != nil || locked.has(accountID, e.TeamID) {
		return err
	}
	e.ID, e.At = newID(), time.Now().UTC()
	for _, hook := range hooks {
		if hook.Off {
			continue
		}
		if err := h.insert(ctx, tx, webhookArgs{hook.ID, e}, river.InsertOpts{Queue: webhookQueue, MaxAttempts: webhookTries}); err != nil {
			return err
		}
	}
	return nil
}

type webhookWorker struct {
	river.WorkerDefaults[webhookArgs]
	hub    *Hub
	client *http.Client
}

// newWebhookWorker makes a worker that never connects to a private network. It
// follows no other address, because the signature is for the one of the user.
func newWebhookWorker(h *Hub) *webhookWorker {
	return &webhookWorker{hub: h, client: &http.Client{
		Transport:     webpage.Transport(h.simulated),
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Work sends an event. The queue tries again after an error.
func (w *webhookWorker) Work(ctx context.Context, job *river.Job[webhookArgs]) error {
	hook, err := w.hub.q.GetWebhook(ctx, db.GetWebhookParams{OwnerID: w.hub.ownerID, ID: job.Args.WebhookID})
	if errors.Is(err, pgx.ErrNoRows) || hook.Off {
		return nil // The user changed it after the event.
	}
	if err != nil {
		return err
	}
	sent := w.send(ctx, hook, job.Args.Event)
	problem := ""
	if sent != nil {
		problem = sent.Error()
	}
	return errors.Join(sent, w.hub.q.NoteWebhook(ctx, db.NoteWebhookParams{OwnerID: w.hub.ownerID, ID: hook.ID, LastError: problem}))
}

func (w *webhookWorker) send(ctx context.Context, hook db.Webhook, e webhookEvent) error {
	secret, err := w.hub.secrets.Open(hook.SealedSecret, w.hub.ownerID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook.Url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Tutti-Signature", core.SignWebhook(secret, time.Now(), body))
	res, err := w.client.Do(req)
	if errors.Is(err, webpage.ErrPrivate) {
		return webpage.ErrPrivate
	}
	if err != nil {
		return errors.New("the address does not answer")
	}
	_ = res.Body.Close()
	if res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("the address answers %d", res.StatusCode)
	}
	return nil
}

func protoWebhook(w db.Webhook) *tuttiv1.Webhook {
	return &tuttiv1.Webhook{Id: w.ID, Url: w.Url, Off: w.Off, LastAt: timestamp(w.LastAt), LastError: w.LastError}
}

// ListWebhooks implements the API.
func (h *Hub) ListWebhooks(ctx context.Context, _ *tuttiv1.ListWebhooksRequest) (*tuttiv1.ListWebhooksResponse, error) {
	hooks, err := h.q.ListWebhooks(ctx, h.ownerID)
	res := &tuttiv1.ListWebhooksResponse{}
	for _, w := range hooks {
		res.Webhooks = append(res.Webhooks, protoWebhook(w))
	}
	return res, err
}

// checkWebhook permits an address without HTTPS only to a simulated hub.
func (h *Hub) checkWebhook(address string) error {
	u, err := url.Parse(address)
	safe := err == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || h.simulated && u.Scheme == "http")
	if !safe || len(address) > maxAddress {
		return invalid("the address must start with https://")
	}
	return nil
}

// SaveWebhook implements the API.
func (h *Hub) SaveWebhook(ctx context.Context, r *tuttiv1.SaveWebhookRequest) (*tuttiv1.SaveWebhookResponse, error) {
	if err := h.checkWebhook(r.Webhook.GetUrl()); err != nil {
		return nil, err
	}
	if id := r.Webhook.Id; id != "" {
		w, err := h.q.ChangeWebhook(ctx, db.ChangeWebhookParams{OwnerID: h.ownerID, ID: id, Url: r.Webhook.Url, Off: r.Webhook.Off})
		return &tuttiv1.SaveWebhookResponse{Webhook: protoWebhook(w)}, found(err, "webhook")
	}
	hooks, err := h.q.ListWebhooks(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if len(hooks) >= maxWebhooks {
		return nil, precondition("you have %d webhooks, which is the maximum", maxWebhooks)
	}
	secret := rand.Text()
	w, err := h.q.CreateWebhook(ctx, db.CreateWebhookParams{
		ID: newID(), OwnerID: h.ownerID, Url: r.Webhook.Url, SealedSecret: h.secrets.Seal(secret, h.ownerID), Off: r.Webhook.Off,
	})
	return &tuttiv1.SaveWebhookResponse{Webhook: protoWebhook(w), Secret: secret}, err
}

// DeleteWebhook implements the API.
func (h *Hub) DeleteWebhook(ctx context.Context, r *tuttiv1.DeleteWebhookRequest) (*tuttiv1.DeleteWebhookResponse, error) {
	n, err := h.q.DeleteWebhook(ctx, db.DeleteWebhookParams{OwnerID: h.ownerID, ID: r.WebhookId})
	return &tuttiv1.DeleteWebhookResponse{}, changed(n, err, "webhook")
}
