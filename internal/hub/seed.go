package hub

import (
	"context"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
)

// Seed adds example people and messages when there are no chats.
func Seed(ctx context.Context, h *Hub, networks []*fake.Network) error {
	chats, err := h.q.ListPersonChats(ctx, ownerID)
	if err != nil || len(chats) > 0 {
		return err
	}
	s := NewFakeService(networks, nil)
	contact := func(address, name string) connector.Contact { return connector.Contact{Address: address, Name: name} }
	messages := []struct {
		network string
		from    connector.Contact
		body    string
	}{
		{"sms", contact("+33600000001", "Sam Rivera"), "Are you free for a beer on Friday?"},
		{"whatsapp", contact("+33600000001", "Sam Rivera"), "The client accepted the quote. Can you send the contract?"},
		{"slack", contact("U0ALICE", "Alice Martin"), "The demo is at 15:00."},
		{"whatsapp", contact("+33600000002", "Alice Martin"), "Did you see the photos from the trip?"},
		{"sms", contact("+33600000003", "Bob Chen"), "I am in the train, call me later."},
		{"slack", contact("U0CAROL", "Carol Diaz"), "I pushed the new mockups."},
		{"telegram", contact("@dan", "Dan Okafor"), "Chess tonight?"},
		{"email", contact("emma@example.com", "Emma Rossi"), "Here is the invoice for December."},
	}
	for _, m := range messages {
		if _, err := s.networks[m.network].Receive(m.from, "", m.body); err != nil {
			return err
		}
	}
	// The same people have a group on two networks.
	alice, dan := "Alice Martin", "Dan Okafor"
	for _, g := range []struct {
		network, title, body string
		members              []connector.Contact
	}{
		{"whatsapp", "Climbing", "Who comes on Sunday?", []connector.Contact{contact("+33600000002", alice), contact("+33600000004", dan)}},
		{"telegram", "Climbing gear", "I have a spare rope.", []connector.Contact{contact("@alice", alice), contact("@dan", dan)}},
	} {
		n := s.networks[g.network]
		id, err := n.AddGroup(g.title, g.members)
		if err != nil {
			return err
		}
		if _, err := n.Receive(g.members[0], id, g.body); err != nil {
			return err
		}
	}
	_, err = h.CreateTopic(ctx, &tuttiv1.CreateTopicRequest{Name: "Work"})
	if err == nil {
		_, err = h.CreateTopic(ctx, &tuttiv1.CreateTopicRequest{Name: "Personal"})
	}
	return err
}
