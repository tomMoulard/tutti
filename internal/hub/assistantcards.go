package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	shortBlock = "```chats"
	batchBlock = "```messages"

	// cardRule tells the LLM how it writes about many chats, or to many people.
	cardRule = `When the user asks what is new, what they missed, or what some chats say in short, answer only with this block:
` + shortBlock + `
{"unread": true, "chats": [{"chat": 2, "text": "What the chat says, in one or two sentences", "waits": true}]}
` + "```" + `
"chat" is the number of the chat. "unread" is true when the user asks only for the unread messages. "waits" is true when the chat waits for an answer of the user.
When the user wants to write to people, or wants a draft of a reply, answer only with this block:
` + batchBlock + `
{"unread": false, "chats": [{"chat": 2, "text": "The message"}]}
` + "```" + `
It has one separate message for each chat, and "unread" is true when the user wants a reply to each unread message. Each person reads only their own message, so it never tells what a different chat says. In a message, call the person only by the "name in a message". If the user does not say who gets the message, and did not select the chats, "chats" is empty.`

	askForReplies = "Draft a reply for each of these chats."
	// A batch that is older has no message on the way. Tutti possibly stopped.
	longestBatch = 5 * time.Minute
)

// splitBlock takes a block such as "```workflow" out of an answer.
func splitBlock(answer, start string) (text, block string, ok bool) {
	before, rest, ok := strings.Cut(answer, start)
	if !ok {
		return answer, "", false
	}
	block, after, _ := strings.Cut(rest, "```")
	return strings.TrimSpace(strings.TrimSpace(before) + "\n" + strings.TrimSpace(after)), block, true
}

// readCard reads the block about many chats that the LLM wrote. ok is false when
// the answer has none.
func (h *Hub) readCard(ctx context.Context, chats []readable, answer string) (m *tuttiv1.AssistantMessage, ok bool, err error) {
	text, block, isShort := splitBlock(answer, shortBlock)
	var isBatch bool
	if !isShort {
		if text, block, isBatch = splitBlock(answer, batchBlock); !isBatch {
			return nil, false, nil
		}
	}
	unread := make([]int32, len(chats))
	for i, c := range chats {
		unread[i] = c.Unread
	}
	lines, err := core.ReadChatLines(block, unread)
	if err != nil { // The user can ask again.
		return &tuttiv1.AssistantMessage{Body: "The model gave an answer that Tutti cannot read."}, true, nil
	}
	m = &tuttiv1.AssistantMessage{Body: text}
	switch {
	case isShort && len(lines.Chats) == 0:
		m.Body = "Nothing new in these chats."
	case isShort:
		m.InShort = inShort(chats, lines)
	case len(lines.Chats) > 0:
		if m.Batch, err = h.newBatch(ctx, chats, lines.Chats); err == nil && len(m.Batch.Messages) == 0 {
			m.Batch, m.Body = nil, "Nobody can get a message in these chats."
		}
	case lines.Unread:
		m.Body = "No unread messages in these chats."
	default:
		m.Body, m.AsksWho = "Who should get it? Choose the chats below, then ask me again.", true
	}
	return m, true, err
}

func inShort(chats []readable, lines core.ChatLines) *tuttiv1.ChatsInShort {
	out := &tuttiv1.ChatsInShort{Unread: lines.Unread}
	for _, l := range lines.Chats {
		c := chats[l.Chat-1]
		out.Chats = append(out.Chats, &tuttiv1.ChatInShort{
			ChatId: c.id(), Network: c.answersOn(), Text: l.Text, Waits: l.Waits, AccountIds: c.accounts(),
		})
	}
	return out
}

// newBatch selects the network and the account of each message: the ones of the
// last message of the chat. A chat that nobody can answer gets no message.
func (h *Hub) newBatch(ctx context.Context, chats []readable, lines []core.ChatLine) (*tuttiv1.Batch, error) {
	out := &tuttiv1.Batch{}
	for _, l := range lines {
		c := chats[l.Chat-1]
		m := &tuttiv1.BatchMessage{
			Id: newID(), ChatId: c.id(), Network: c.answersOn(), Body: l.Text, Selected: true, AccountIds: c.accounts(),
		}
		if personID := c.GetPersonId(); personID != "" {
			to := c.identity(m.Network)
			if to == nil || to.NoReply || to.Blocked {
				continue
			}
			accounts, err := h.lastAccounts(ctx, personID)
			if err != nil {
				return nil, err
			}
			m.AccountId = accounts[m.Network]
			m.Body = core.PublicNames(m.Body, c.Title, publicName(to))
		}
		out.Messages = append(out.Messages, m)
	}
	return out, nil
}

// answersOn returns the network of the last message that the assistant can read.
func (r readable) answersOn() string {
	for _, m := range slices.Backward(r.messages) {
		if m.Network != "" {
			return m.Network
		}
	}
	return r.networks[0]
}

// accounts returns the accounts of the messages that the assistant read.
func (r readable) accounts() []string {
	var out []string
	for _, m := range r.messages {
		if m.AccountId != "" && !slices.Contains(out, m.AccountId) {
			out = append(out, m.AccountId)
		}
	}
	return out
}

func (r readable) identity(network string) *tuttiv1.Identity {
	for _, i := range r.Identities {
		if i.Network == network {
			return i
		}
	}
	return nil
}

// publicName returns the name that a person uses on a network, or nothing when
// the network knows only an address.
func publicName(i *tuttiv1.Identity) string {
	if i == nil || i.DisplayName == i.Address || core.IsNumber(i.DisplayName) {
		return ""
	}
	return i.DisplayName
}

// chosen keeps the chats that the user selected. Without a choice, it keeps all.
func chosen(chats []readable, choice *tuttiv1.ChatChoice) []readable {
	if choice == nil {
		return chats
	}
	return slices.DeleteFunc(chats, func(c readable) bool { return !slices.Contains(choice.ChatIds, c.id()) })
}

// writeCard returns what the database keeps of a message with a card.
func writeCard(m *tuttiv1.AssistantMessage) ([]byte, error) {
	return protojson.Marshal(&tuttiv1.AssistantMessage{InShort: m.InShort, Batch: m.Batch, AsksWho: m.AsksWho, FromPersonId: m.FromPersonId})
}

func savedCard(data []byte) (*tuttiv1.AssistantMessage, error) {
	m := &tuttiv1.AssistantMessage{}
	if data == nil {
		return m, nil
	}
	return m, protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(data, m)
}

// openChats are the chats that the cards can show: not a hidden one, and not one
// of a closed space.
type openChats struct {
	hub    *Hub
	byID   map[string]*tuttiv1.Chat
	closed shut
}

func (h *Hub) openChats(ctx context.Context) (openChats, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return openChats{}, err
	}
	out := openChats{h, map[string]*tuttiv1.Chat{}, closed}
	list, err := h.ListChats(ctx, &tuttiv1.ListChatsRequest{})
	for _, c := range list.GetChats() {
		out.byID[chatID(c)] = c
	}
	return out, err
}

func chatID(c *tuttiv1.Chat) string { return c.GetPersonId() + c.GetTeamId() }

// cardPart is what a card has about one chat.
type cardPart interface {
	GetChatId() string
	GetAccountIds() []string
}

// of returns the chat of a part of a card. It returns nil when the chat is
// closed, or only one of the accounts that the text is about.
func (c openChats) of(ctx context.Context, p cardPart) (*tuttiv1.Chat, error) {
	if c.closed.hasAny(p.GetAccountIds(), "") {
		return nil, nil
	}
	return c.find(ctx, p.GetChatId())
}

// open returns the chat of a part of a card, and refuses a closed one.
func (c openChats) open(ctx context.Context, p cardPart) (*tuttiv1.Chat, error) {
	chat, err := c.of(ctx, p)
	if err != nil || chat != nil {
		return chat, err
	}
	if err := c.hub.guard(ctx, p.GetChatId()); err != nil {
		return nil, err
	}
	return nil, precondition("this chat is not open now")
}

// find returns a chat, also when its person is a part of a different one now. It
// returns nil for a closed chat.
func (c openChats) find(ctx context.Context, id string) (*tuttiv1.Chat, error) {
	if chat := c.byID[id]; chat != nil {
		return chat, nil
	}
	now, err := c.hub.currentPerson(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // A team, or a person that does not exist now.
	}
	return c.byID[now], err
}

// fillCard adds the card to a message of the conversation, without the chats
// that are closed now. It is false when nothing stays.
func (h *Hub) fillCard(ctx context.Context, m *tuttiv1.AssistantMessage, row db.AssistantMessage, chats openChats) (bool, error) {
	card, err := savedCard(row.Card)
	if err != nil {
		return false, err
	}
	m.InShort, m.Batch, m.AsksWho = card.InShort, card.Batch, card.AsksWho
	if card.FromPersonId != "" {
		if chat, err := chats.find(ctx, card.FromPersonId); err != nil {
			return false, err
		} else if chat != nil {
			m.Body = strings.Replace(m.Body, "A message came", chat.Title+" wrote", 1)
		}
	}
	if s := m.InShort; s != nil {
		if s.Chats, err = keepOpen(ctx, chats, s.Chats, func(c *tuttiv1.ChatInShort, id string) { c.ChatId = id }); err != nil {
			return false, err
		}
		return len(s.Chats) > 0, nil
	}
	if b := m.Batch; b != nil {
		if err := h.fillStatus(ctx, m.Id, b); err != nil {
			return false, err
		}
		if b.Messages, err = keepOpen(ctx, chats, b.Messages, func(x *tuttiv1.BatchMessage, id string) { x.ChatId = id }); err != nil {
			return false, err
		}
		return len(b.Messages) > 0, nil
	}
	return true, nil
}

// keepOpen removes the parts of a card whose chat is closed, and gives the other
// ones the current ID of their chat.
func keepOpen[T cardPart](ctx context.Context, chats openChats, parts []T, setChat func(T, string)) ([]T, error) {
	var out []T
	for _, p := range parts {
		chat, err := chats.of(ctx, p)
		if err != nil {
			return nil, err
		}
		if chat != nil {
			setChat(p, chatID(chat))
			out = append(out, p)
		}
	}
	return out, nil
}

// batchClientID makes sure that a message of a batch leaves one time at most.
func batchClientID(messageID string, m *tuttiv1.BatchMessage) string {
	return "batch:" + messageID + ":" + m.Id
}

// settleBatches writes in the cards what happened with these messages. After
// their deletion, nothing else tells that they left.
func (h *Hub) settleBatches(ctx context.Context, q *db.Queries, messages []string) error {
	rows, err := q.LockCardsOfMessages(ctx, db.LockCardsOfMessagesParams{OwnerID: h.ownerID, Messages: messages})
	if err != nil {
		return err
	}
	for _, row := range rows {
		card, err := savedCard(row.Card)
		if err != nil {
			return err
		}
		if err := h.fillStatus(ctx, row.ID, card.Batch); err != nil {
			return err
		}
		if err := h.saveCard(ctx, q, row.ID, card); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) saveCard(ctx context.Context, q *db.Queries, messageID string, card *tuttiv1.AssistantMessage) error {
	data, err := writeCard(card)
	if err != nil {
		return err
	}
	return q.SetAssistantCard(ctx, db.SetAssistantCardParams{OwnerID: h.ownerID, ID: messageID, Card: data})
}

// fillStatus tells for each message of a sent batch if it left.
func (h *Hub) fillStatus(ctx context.Context, messageID string, b *tuttiv1.Batch) error {
	if b.State != tuttiv1.BatchState_BATCH_STATE_SENT {
		return nil
	}
	inChats, err := h.batchMessages(ctx, messageID, b.Messages)
	if err != nil {
		return err
	}
	for _, m := range b.Messages {
		if !m.Selected {
			continue
		}
		sent := inChats[m.Id]
		switch {
		case sent != nil:
			m.Status, m.Error = leftAs(sent)
		case m.Status == tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENT: // See settleBatches.
		case m.Error != "":
			m.Status = tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED
		case time.Since(b.DecidedAt.AsTime()) > longestBatch:
			m.Status, m.Error = tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED, "This message did not leave Tutti."
		default:
			m.Status = tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED
		}
	}
	return nil
}

// batchMessages returns the messages of a batch as they are in their chats, by
// their ID in the batch. One that Tutti did not make is not in the result.
func (h *Hub) batchMessages(ctx context.Context, messageID string, batch []*tuttiv1.BatchMessage) (map[string]*tuttiv1.Message, error) {
	inBatch := make(map[string]string, len(batch))
	for _, m := range batch {
		inBatch[batchClientID(messageID, m)] = m.Id
	}
	rows, err := h.q.FindMessagesByClientIDs(ctx, db.FindMessagesByClientIDsParams{
		OwnerID: h.ownerID, ClientIds: slices.Collect(maps.Keys(inBatch)),
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	batchID := make(map[string]string, len(rows))
	for i, r := range rows {
		ids[i], batchID[r.ID] = r.ID, inBatch[r.ClientID]
	}
	list, err := h.loadMessages(ctx, ids)
	out := make(map[string]*tuttiv1.Message, len(list))
	for _, m := range list {
		out[batchID[m.Id]] = m
	}
	return out, err
}

// leftAs returns the state of a message with one delivery or more. One that
// failed is the most important.
func leftAs(m *tuttiv1.Message) (tuttiv1.DeliveryStatus, string) {
	status := tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENT
	if m.ScheduledAt != nil {
		status = tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED
	}
	for _, d := range m.Deliveries {
		switch d.Status {
		case tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED:
			return d.Status, d.Error
		case tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED, tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENDING:
			status = d.Status
		}
	}
	return status, ""
}

// changeBatch changes the batch of a message in the open conversation. Only one
// request at a time can do it.
func (h *Hub) changeBatch(ctx context.Context, messageID string, change func(context.Context, *tuttiv1.Batch) error) (*tuttiv1.Batch, error) {
	space, err := h.talkSpace(ctx)
	if err != nil {
		return nil, err
	}
	var batch *tuttiv1.Batch
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		row, err := q.LockAssistantMessage(ctx, db.LockAssistantMessageParams{OwnerID: h.ownerID, ID: messageID, SpaceID: optional(space)})
		if err != nil {
			return found(err, "message")
		}
		card, err := savedCard(row.Card)
		if err != nil {
			return err
		}
		if batch = card.Batch; batch == nil {
			return invalid("this message has no messages to send")
		}
		if err := change(ctx, batch); err != nil {
			return err
		}
		return h.saveCard(ctx, q, messageID, card)
	})
	h.assistantChanged()
	return batch, err
}

// DecideBatch implements the API.
func (h *Hub) DecideBatch(ctx context.Context, r *tuttiv1.DecideBatchRequest) (*tuttiv1.DecideBatchResponse, error) {
	if r.State == tuttiv1.BatchState_BATCH_STATE_UNSPECIFIED || tuttiv1.BatchState_name[int32(r.State)] == "" {
		return nil, invalid("send the messages, keep them, or drop them")
	}
	chats, err := h.openChats(ctx)
	if err != nil {
		return nil, err
	}
	batch, err := h.changeBatch(ctx, r.AssistantMessageId, func(ctx context.Context, b *tuttiv1.Batch) error {
		if b.State != tuttiv1.BatchState_BATCH_STATE_UNSPECIFIED {
			return precondition("you decided about these messages already")
		}
		b.State, b.DecidedAt = r.State, timestamppb.Now()
		return takeChoice(ctx, chats, b.Messages, r.Messages)
	})
	if err != nil || batch.State != tuttiv1.BatchState_BATCH_STATE_SENT {
		return &tuttiv1.DecideBatchResponse{}, err
	}
	ctx = context.WithoutCancel(ctx) // The user can leave the page while they leave.
	for _, m := range batch.Messages {
		if m.Selected {
			err = errors.Join(err, h.sendOfBatch(ctx, chats, r.AssistantMessageId, m))
		}
	}
	return &tuttiv1.DecideBatchResponse{}, err
}

// takeChoice writes the texts and the selection of the user in a batch.
func takeChoice(ctx context.Context, chats openChats, batch, choice []*tuttiv1.BatchMessage) error {
	for _, m := range batch {
		i := slices.IndexFunc(choice, func(x *tuttiv1.BatchMessage) bool { return x.Id == m.Id })
		if m.Selected = i >= 0 && choice[i].Selected; !m.Selected {
			continue
		}
		if _, err := chats.open(ctx, m); err != nil {
			return err
		}
		if err := checkBody(choice[i].Body); err != nil {
			return err
		}
		m.Body = choice[i].Body
	}
	return nil
}

// sendOfBatch sends one message to its chat. A problem before the message exists
// stays in the card, and the other messages still leave.
func (h *Hub) sendOfBatch(ctx context.Context, chats openChats, messageID string, m *tuttiv1.BatchMessage) error {
	problem := h.sendToChat(ctx, chats, batchClientID(messageID, m), m)
	text := ""
	if problem != nil {
		text = plain(problem) + "."
	}
	_, err := h.changeBatch(ctx, messageID, func(_ context.Context, b *tuttiv1.Batch) error {
		for _, x := range b.Messages {
			if x.Id == m.Id {
				x.Error = text
			}
		}
		return nil
	})
	return err
}

func (h *Hub) sendToChat(ctx context.Context, chats openChats, clientID string, m *tuttiv1.BatchMessage) error {
	chat, err := chats.open(ctx, m)
	if err != nil {
		return err
	}
	if teamID := chat.GetTeamId(); teamID != "" {
		_, err = h.SendTeamMessage(ctx, &tuttiv1.SendTeamMessageRequest{TeamId: teamID, Body: m.Body, ClientId: clientID})
		return err
	}
	_, err = h.SendMessage(ctx, &tuttiv1.SendMessageRequest{
		PersonId: chat.GetPersonId(), Network: m.Network, AccountId: m.AccountId, Body: m.Body, ClientId: clientID,
	})
	return err
}

// RetryBatchMessage implements the API.
func (h *Hub) RetryBatchMessage(ctx context.Context, r *tuttiv1.RetryBatchMessageRequest) (*tuttiv1.RetryBatchMessageResponse, error) {
	chats, err := h.openChats(ctx)
	if err != nil {
		return nil, err
	}
	var failed *tuttiv1.BatchMessage
	_, err = h.changeBatch(ctx, r.AssistantMessageId, func(ctx context.Context, b *tuttiv1.Batch) error {
		if err := h.fillStatus(ctx, r.AssistantMessageId, b); err != nil {
			return err
		}
		i := slices.IndexFunc(b.Messages, func(m *tuttiv1.BatchMessage) bool {
			return m.Id == r.BatchMessageId && m.Status == tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED
		})
		if i < 0 {
			return found(pgx.ErrNoRows, "failed message")
		}
		failed = b.Messages[i]
		_, err := chats.open(ctx, failed)
		return err
	})
	if err != nil {
		return nil, err
	}
	inChats, err := h.batchMessages(ctx, r.AssistantMessageId, []*tuttiv1.BatchMessage{failed})
	if err != nil {
		return nil, err
	}
	sent := inChats[failed.Id]
	if sent == nil {
		return &tuttiv1.RetryBatchMessageResponse{}, h.sendOfBatch(ctx, chats, r.AssistantMessageId, failed)
	}
	for _, d := range sent.Deliveries {
		if d.Status != tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED {
			continue
		}
		if _, err := h.RetryDelivery(ctx, &tuttiv1.RetryDeliveryRequest{DeliveryId: d.Id}); err != nil {
			return nil, err
		}
	}
	return &tuttiv1.RetryBatchMessageResponse{}, nil
}

// cardText tells the LLM what a card of its own says.
func cardText(m *tuttiv1.AssistantMessage, chats []readable, closed shut) string {
	titles := map[string]string{}
	for _, c := range chats {
		titles[c.id()] = c.Title
	}
	var b strings.Builder
	b.WriteString(m.Body)
	add := func(format string, p cardPart, text string) {
		if title := titles[p.GetChatId()]; title != "" && !closed.hasAny(p.GetAccountIds(), "") {
			fmt.Fprintf(&b, format, title, text)
		}
	}
	for _, c := range m.InShort.GetChats() {
		add("\n%s: %s", c, c.Text)
	}
	for _, x := range m.Batch.GetMessages() {
		add("\nMessage to %s: %s", x, x.Body)
	}
	return strings.TrimSpace(b.String())
}

// facts writes what the LLM must know about a chat.
func (r readable) facts() string {
	name := cmp.Or(publicName(r.identity(r.answersOn())), "none, so write no name")
	if r.GetTeamId() != "" {
		name = "a team, so greet everyone"
	}
	return fmt.Sprintf("networks: %s; unread messages: %d; name in a message: %s", strings.Join(r.networks, ", "), r.Unread, name)
}
