package hub

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// Seed adds example people and messages when there are no chats.
func Seed(ctx context.Context, h *Hub, networks []*fake.Network) error {
	chats, err := h.q.ListPersonChats(ctx, db.ListPersonChatsParams{OwnerID: h.ownerID, Closed: []string{}})
	if err != nil || len(chats) > 0 {
		return err
	}
	s := newFakeService(h, networks, nil)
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
		n := s.networks[m.network]
		first := connector.MessageReceived{Body: m.body, At: time.Now()}
		if m.network == "email" {
			first.Files = []connector.File{{Name: "Invoice 114.pdf", MediaType: "application/pdf", Data: []byte("%PDF-1.4\n%%EOF\n")}}
		}
		e, err := n.ReceiveMessage(m.from, "", first)
		if err != nil {
			return err
		}
		if m.from.Name == "Carol Diaz" {
			if err := seedThread(n, e); err != nil {
				return err
			}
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

// seedThread adds an answer of the owner with a reaction, and a thread with a
// picture.
func seedThread(n *fake.Network, first connector.MessageReceived) error {
	n.Emit(connector.MessageReceived{
		Conversation: first.Conversation, ExternalID: "seed-answer", Body: "They look great.", At: time.Now(), ReplyTo: first.ExternalID,
	})
	n.Emit(connector.ReactionChanged{
		ConversationID: first.Conversation.ID, ExternalID: "seed-answer", From: first.Sender, Emoji: "🎉", At: time.Now(),
	})
	_, err := n.ReceiveMessage(*first.Sender, "", connector.MessageReceived{
		Body: "Here is the first page. Is the title too large?", At: time.Now(), ReplyTo: first.ExternalID,
		Files: []connector.File{{Name: "mockup.png", MediaType: "image/png", Data: seedPicture()}},
	})
	return err
}

func seedPicture() []byte {
	const w, h = 480, 320
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(200 - y/4), uint8(210 - x/8), uint8(220 - x/16), 255} //nolint:gosec // The values are 120 to 220.
			if y < 60 || (x > 40 && x < 260 && y > 110 && y < 140) {
				c = color.RGBA{40, 42, 46, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m) // A buffer in memory gives no error.
	return b.Bytes()
}
