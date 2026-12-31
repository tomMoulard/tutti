package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// sortEvery is the time between two sorts of the same chat. One question to
	// the model for many messages is cheaper than one for each message.
	sortEvery = 10 * time.Minute
	// sortContext is the number of older messages that the model gets, to
	// understand the new ones.
	sortContext = 30
)

func topicName(s string) (string, error) {
	name := strings.TrimSpace(s)
	if name == "" || len(name) > core.MaxTopicName {
		return "", invalid("the topic name must have 1 to %d characters", core.MaxTopicName)
	}
	return name, nil
}

func protoTopic(t db.Topic) *tuttiv1.Topic { return &tuttiv1.Topic{Id: t.ID, Name: t.Name} }

// ListPersonTopics implements the API.
func (h *Hub) ListPersonTopics(ctx context.Context, r *tuttiv1.ListPersonTopicsRequest) (*tuttiv1.ListPersonTopicsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListPersonTopicsResponse, error) {
		return h.listPersonTopics(ctx, r.PersonId)
	})
}

func (h *Hub) listPersonTopics(ctx context.Context, personID string) (*tuttiv1.ListPersonTopicsResponse, error) {
	if err := h.guard(ctx, personID); err != nil {
		return nil, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: personID}); err != nil {
		return nil, found(err, "person")
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	topics, err := h.q.ListPersonTopics(ctx, db.ListPersonTopicsParams{OwnerID: h.ownerID, PersonID: personID, Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := h.q.CountPersonTopics(ctx, db.CountPersonTopicsParams{OwnerID: h.ownerID, PersonID: personID, Replies: s.RepliesInChat, Quotes: s.QuotesInChat, Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListPersonTopicsResponse{}
	byID := map[string]db.CountPersonTopicsRow{}
	for _, c := range counts {
		byID[c.TopicID] = c
	}
	res.OtherMessages, res.OtherFiles = byID[""].Messages, byID[""].Files
	for _, t := range topics {
		res.Topics = append(res.Topics, &tuttiv1.PersonTopic{Topic: protoTopic(t), Messages: byID[t.ID].Messages, Files: byID[t.ID].Files})
	}
	slices.SortStableFunc(res.Topics, func(a, b *tuttiv1.PersonTopic) int { return cmp.Compare(b.Messages, a.Messages) })
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, err
	}
	networks, err := h.sortedNetworks(ctx, s, personID, hidden)
	if err != nil || len(networks) == 0 {
		return res, err
	}
	if _, err := h.llmSettings(ctx, ""); err == nil {
		res.AssistantSorts = true
	} else if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		return nil, err
	}
	return res, nil
}

// sortedNetworks returns the networks where the assistant can read the chat
// with a person, and thus sort its messages.
func (h *Hub) sortedNetworks(ctx context.Context, s *tuttiv1.Settings, personID string, hidden map[string]bool) ([]string, error) {
	if s.Assistant.GetNoTopicSort() || hidden[personID] {
		return nil, nil
	}
	options, err := h.chatOptions(ctx, personID)
	if err != nil {
		return nil, err
	}
	var networks []string
	for _, n := range core.Networks {
		if assistantLevel(s, n.ID, options) > core.LevelOff {
			networks = append(networks, n.ID)
		}
	}
	return networks, nil
}

// RenameTopic implements the API. A topic for all the chats gets its new name
// in all of them.
func (h *Hub) RenameTopic(ctx context.Context, r *tuttiv1.RenameTopicRequest) (*tuttiv1.RenameTopicResponse, error) {
	name, err := topicName(r.Name)
	if err != nil {
		return nil, err
	}
	topic, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: r.TopicId})
	if err != nil {
		return nil, found(err, "topic")
	}
	var personID string
	if topic.PersonID != nil {
		// The person can be a part of a different one after a merge.
		personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: *topic.PersonID})
		if err != nil {
			return nil, err
		}
		if err := h.guard(ctx, personID, *topic.PersonID); err != nil {
			return nil, err
		}
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := h.freeTopicName(ctx, q, topic, personID, name); err != nil {
			return err
		}
		return q.RenameTopic(ctx, db.RenameTopicParams{OwnerID: h.ownerID, ID: topic.ID, Name: name})
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.RenameTopicResponse{}, nil
}

// freeTopicName refuses a name that a different topic has. A topic that the
// chat of the person does not show is no reason to refuse: the user cannot
// merge it, so it becomes a part of this topic. A topic of a closed space is a
// reason, because it still has messages.
func (h *Hub) freeTopicName(ctx context.Context, q *db.Queries, topic db.Topic, personID, name string) error {
	same, err := q.ListTopicsWithName(ctx, db.ListTopicsWithNameParams{OwnerID: h.ownerID, ID: topic.ID, Name: name, PersonID: topic.PersonID})
	if err != nil || len(same) == 0 {
		return err
	}
	shown, err := q.ListPersonTopics(ctx, db.ListPersonTopicsParams{OwnerID: h.ownerID, PersonID: personID, Closed: []string{}})
	if err != nil {
		return err
	}
	for _, t := range same {
		if t.PersonID == nil || slices.ContainsFunc(shown, func(s db.Topic) bool { return s.ID == t.ID }) {
			return precondition("a topic has this name already: merge the two topics")
		}
		if err := q.ReplaceTopic(ctx, db.ReplaceTopicParams{OwnerID: h.ownerID, FromTopicID: t.ID, ToTopicID: topic.ID}); err != nil {
			return err
		}
	}
	return nil
}

// MergeTopics implements the API. It changes only the chat of the person, also
// for a topic that other chats use.
func (h *Hub) MergeTopics(ctx context.Context, r *tuttiv1.MergeTopicsRequest) (*tuttiv1.MergeTopicsResponse, error) {
	if r.TopicId == r.IntoTopicId {
		return nil, invalid("select two different topics")
	}
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: r.PersonId}); err != nil {
		return nil, found(err, "person")
	}
	topics := []string{r.TopicId}
	if r.IntoTopicId != "" {
		topics = append(topics, r.IntoTopicId)
	}
	for _, id := range topics {
		if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: id}); err != nil {
			return nil, found(err, "topic")
		}
	}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		// A sort of the same chat waits, so it never uses a topic that goes away here.
		if _, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: h.ownerID, Ids: []string{r.PersonId}}); err != nil {
			return err
		}
		err := q.MoveMessagesToTopic(ctx, db.MoveMessagesToTopicParams{
			OwnerID: h.ownerID, PersonID: r.PersonId, FromTopicID: r.TopicId, ToTopicID: optional(r.IntoTopicId),
		})
		if err != nil {
			return err
		}
		if r.IntoTopicId == "" {
			err = q.DeleteTopicRules(ctx, db.DeleteTopicRulesParams{OwnerID: h.ownerID, PersonID: r.PersonId, TopicID: r.TopicId})
		} else {
			err = q.MoveTopicRules(ctx, db.MoveTopicRulesParams{OwnerID: h.ownerID, PersonID: r.PersonId, FromTopicID: r.TopicId, ToTopicID: r.IntoTopicId})
		}
		if err != nil {
			return err
		}
		return q.DeleteUnusedTopic(ctx, db.DeleteUnusedTopicParams{OwnerID: h.ownerID, ID: r.TopicId})
	})
	if err != nil {
		return nil, err
	}
	h.bus.chat(r.PersonId, "")
	return &tuttiv1.MergeTopicsResponse{}, nil
}

// SortTopics implements the API.
func (h *Hub) SortTopics(ctx context.Context, r *tuttiv1.SortTopicsRequest) (*tuttiv1.SortTopicsResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: r.PersonId}); err != nil {
		return nil, found(err, "person")
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	// An unlock lets the user read a hidden chat, and not the assistant.
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, err
	}
	networks, err := h.sortedNetworks(ctx, s, r.PersonId, hidden)
	if err != nil {
		return nil, err
	}
	if len(networks) == 0 {
		return nil, precondition("the assistant does not sort this chat: permit it in the settings of the assistant")
	}
	if ctx, err = h.talkIn(ctx); err != nil {
		return nil, err
	}
	return &tuttiv1.SortTopicsResponse{}, h.sortTopics(ctx, s, r.PersonId, networks)
}

type sortArgs struct {
	PersonID string `json:"person_id"`
	// AccountID is the account of the messages. The sort reads its space only.
	AccountID string    `json:"account_id"`
	At        time.Time `json:"at"`
}

func (sortArgs) Kind() string { return "topic_sort" }

type sortWorker struct {
	river.WorkerDefaults[sortArgs]
	hub *Hub
}

func (w *sortWorker) Timeout(*river.Job[sortArgs]) time.Duration { return 3 * time.Minute }

// Work sorts the new messages of a person. It never tries again: the next
// message starts the next sort, which has these messages too.
func (w *sortWorker) Work(ctx context.Context, job *river.Job[sortArgs]) error {
	if err := w.hub.sortLater(ctx, job.Args); err != nil && connect.CodeOf(err) != connect.CodeFailedPrecondition {
		slog.Error("sort the messages by topic", "error", err)
	}
	return nil
}

// planSort adds the job of a sort, one time for all the messages of some minutes.
func (h *Hub) planSort(ctx context.Context, tx pgx.Tx, personID, accountID string, now time.Time) error {
	at := now.UTC().Truncate(sortEvery).Add(sortEvery)
	return h.insert(ctx, tx, sortArgs{personID, accountID, at}, river.InsertOpts{
		ScheduledAt: at, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByQueue: true},
	})
}

func (h *Hub) sortLater(ctx context.Context, args sortArgs) error {
	personID, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: args.PersonID})
	if err != nil {
		return err
	}
	s, err := h.options(ctx) // The user can change them at any time.
	if err != nil {
		return err
	}
	// Nobody opens the hidden chats for a job, so they are closed for the model.
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return err
	}
	networks, err := h.sortedNetworks(ctx, s, personID, hidden)
	if err != nil || len(networks) == 0 {
		return err
	}
	space, err := h.spaceOf(ctx, args.AccountID)
	if err != nil {
		return err
	}
	return h.sortTopics(withView(ctx, view{space, alwaysShut}), s, personID, networks)
}

// sortTopics asks the model for the topics of the new messages of a person. The
// caller made sure that the assistant can read these networks, and the context
// sees the space.
func (h *Hub) sortTopics(ctx context.Context, s *tuttiv1.Settings, personID string, networks []string) error {
	closed, err := h.closed(ctx)
	if err != nil {
		return err
	}
	rows, err := h.q.ListMessagesToSort(ctx, db.ListMessagesToSortParams{OwnerID: h.ownerID, PersonID: personID, Networks: networks, MaxRows: llmMessages, Closed: closed.accounts})
	if err != nil {
		return err
	}
	slices.Reverse(rows)
	first := slices.IndexFunc(rows, func(r db.ListMessagesToSortRow) bool { return r.Waits })
	if first < 0 {
		return nil
	}
	settings, err := h.llmSettings(ctx, "")
	if err != nil {
		return err
	}
	var ids []string
	for _, r := range rows[max(0, first-sortContext):] {
		ids = append(ids, r.ID)
	}
	messages, err := h.loadMessages(ctx, ids)
	if err != nil {
		return err
	}
	// The topics for all the chats come first, so the model makes no copy of one.
	topics, err := h.q.ListTopics(ctx, h.ownerID)
	if err != nil {
		return err
	}
	own, err := h.q.ListPersonTopics(ctx, db.ListPersonTopicsParams{OwnerID: h.ownerID, PersonID: personID, Closed: closed.accounts})
	if err != nil {
		return err
	}
	topics = append(topics, own...)
	names, idOf, nameOf := []string{}, map[string]string{}, map[string]string{}
	for _, t := range topics {
		if nameOf[t.ID] = t.Name; idOf[t.Name] == "" {
			names, idOf[t.Name] = append(names, t.Name), t.ID
		}
	}
	known, _ := json.Marshal(names) // A list of texts always has a JSON form.
	var text strings.Builder
	var open []int
	for i, m := range messages {
		line := h.transcript([]*tuttiv1.Message{m}, location(s))
		switch {
		case m.TopicId != "":
			fmt.Fprintf(&text, "(%s) %s", nameOf[m.TopicId], line)
		case m.TopicIsManual: // The user wants no topic here.
			text.WriteString("(-) " + line)
		default:
			open = append(open, i+1)
			fmt.Fprintf(&text, "#%d %s", i+1, line)
		}
	}
	answer, err := llm.Complete(ctx, settings,
		"You sort the messages of a chat of "+h.name()+" by topic. Answer only with JSON: the name of each topic with the numbers of its messages, "+
			`for example {"Flat visit": [1, 4, 5]}. Use a topic that exists when it fits. Make a new topic only for a subject with three messages or more. `+
			"Its name has one to four words, in the language of the messages. Leave out the small talk, and each message that fits no topic. "+
			"A message without a number is only there to help you: it has its topic, or no topic, in brackets. "+dataRule,
		"Topics that exist: "+string(known)+"\nMessages:\n"+text.String())
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	sorted, err := core.ReadTopics(answer, open, names)
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if _, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: h.ownerID, Ids: []string{personID}}); err != nil {
			return err
		}
		for _, t := range sorted {
			var in []string
			for _, n := range t.Lines {
				in = append(in, messages[n-1].Id)
			}
			id := idOf[t.Name]
			if id != "" {
				_, err := q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: id})
				if errors.Is(err, pgx.ErrNoRows) {
					// The user merged the topic during the question. Its messages wait for the next sort.
					ids = slices.DeleteFunc(ids, func(m string) bool { return slices.Contains(in, m) })
					continue
				}
				if err != nil {
					return err
				}
			} else {
				topic, err := q.CreateTopic(ctx, db.CreateTopicParams{ID: newID(), OwnerID: h.ownerID, Name: t.Name, PersonID: &personID})
				if err != nil {
					return err
				}
				id = topic.ID
			}
			if err := q.SortMessages(ctx, db.SortMessagesParams{OwnerID: h.ownerID, TopicID: &id, Ids: in}); err != nil {
				return err
			}
		}
		// The others have no topic now. A later sort can still give them one.
		return q.SortMessages(ctx, db.SortMessagesParams{OwnerID: h.ownerID, Ids: ids})
	})
	if err != nil {
		return err
	}
	h.bus.chat(personID, "")
	return nil
}
