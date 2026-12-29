package email

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/tomMoulard/tutti/internal/connector"
)

// cursor is the place in each folder where the next page ends. A number of 0
// means that Tutti did not read the folder, and 1 means its start.
type cursor struct{ Inbox, Sent imap.UID }

// Older implements connector.Historian. It uses its own connection, because
// the one of Run waits for new mail.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	people := receivers(conversationID)
	if len(people) == 0 {
		return out, errors.New("this is not an email conversation")
	}
	var at cursor
	var next time.Time // The latest place of the folders that have more.
	if json.Unmarshal([]byte(before.ID), &at) != nil {
		at = cursor{} // The ID of a mail.
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // Closes the connection.
	client, err := c.login.dialIMAP(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = client.Close() }()
	sent, err := sentFolder(client)
	if err != nil {
		return out, err
	}
	read := func(f *folder, end *imap.UID) error {
		if f.name == "" || *end == 1 {
			*end = 1
			return nil
		}
		uids, err := c.findOlder(client, f, people, before.At, *end)
		if err != nil {
			return err
		}
		if *end = 1; len(uids) > batchSize {
			uids = uids[len(uids)-batchSize:]
			*end = uids[0]
		}
		if len(uids) == 0 {
			return nil
		}
		events, err := connector.Collect(func(sink connector.Sink) error { return c.readBatch(ctx, client, f, uids, sink) })
		out.Events = append(out.Events, events...)
		if *end > 1 {
			oldest := before.At
			for _, e := range events {
				if at := timeOf(e); at.Before(oldest) {
					oldest = at
				}
			}
			if oldest.After(next) {
				next = oldest
			}
		}
		return err
	}
	if err := cmp.Or(read(&folder{name: sent, sent: true}, &at.Sent), read(&folder{name: "INBOX"}, &at.Inbox)); err != nil {
		return connector.Page{}, err
	}
	slices.SortStableFunc(out.Events, func(a, b connector.Event) int { return timeOf(a).Compare(timeOf(b)) })
	if at.Inbox == 1 && at.Sent == 1 {
		return out, nil
	}
	id, err := json.Marshal(at)
	out.Next = &connector.Place{ID: string(id), At: next}
	return out, err
}

func timeOf(e connector.Event) time.Time {
	m, _ := e.(connector.MessageReceived)
	return m.At
}

// findOlder returns the mails with these people, in the order of the server.
func (*Connector) findOlder(client *imapclient.Client, f *folder, people []string, before time.Time, end imap.UID) ([]imap.UID, error) {
	state, err := client.Select(f.name, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil || state.NumMessages == 0 {
		return nil, err
	}
	f.validity = state.UIDValidity
	criteria := &imap.SearchCriteria{}
	if end > 1 {
		criteria.UID = []imap.UIDSet{{{Start: 1, Stop: end - 1}}}
	} else {
		criteria.Before = before.AddDate(0, 0, 2) // The server compares only the days, in its own time zone.
	}
	field := func(name, address string) imap.SearchCriteria {
		return imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: name, Value: address}}}
	}
	for _, p := range people {
		copied := imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{field("To", p), field("Cc", p)}}}
		if f.sent {
			criteria.And(&copied)
		} else {
			criteria.And(&imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{field("From", p), copied}}})
		}
	}
	found, err := client.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := found.AllUIDs()
	slices.Sort(uids)
	return uids, nil
}
