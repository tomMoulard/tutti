package hub_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// pairs is the suggestions as text, for all the persons or for one.
func pairs(t *testing.T, e *Env, person string) string {
	t.Helper()
	var out []string
	for _, s := range Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{PersonId: person}))(t).Suggestions {
		out = append(out, fmt.Sprintf("%s < %s: %s", s.Keep.Name, s.Merge.Name, s.Reason))
	}
	return strings.Join(out, "\n")
}

func identity(t *testing.T, e *Env, person, network string) string {
	t.Helper()
	all := chat(t, e, person).Person.Identities
	i := slices.IndexFunc(all, func(x *v1.Identity) bool { return x.Network == network })
	if i < 0 {
		t.Fatalf("no %s in %v", network, all)
	}
	return all[i].Id
}

func TestSuggestionsWithTheirReasons(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	// The number comes first, but the chat keeps the name.
	number := e.Receive("sms", "+33600000009", "", "Hi, it is Noor. New phone!")
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "hey")
	e.Receive("signal", "+33600000008", "", "It is Nobody.")
	e.Receive("email", "s.haddad@studio.example", "", "the plans")
	e.Receive("whatsapp", "+33600000003", "Bob Chen", "hello")
	wrote := "Noor Haddad < +33600000009: Noor wrote: “it is Noor.”"
	if got := pairs(t, e, ""); got != wrote {
		t.Errorf("all = %q", got)
	}
	if got := pairs(t, e, noor); got != wrote+"\nNoor Haddad < s.haddad@studio.example: same family name" {
		t.Errorf("for Noor = %q", got)
	}
	if got := pairs(t, e, number); got != "+33600000009 < Noor Haddad: Noor wrote: “it is Noor.”" {
		t.Errorf("for the number = %q", got)
	}
	// With two persons named Noor, only the user knows which one it is.
	e.Receive("slack", "U0NOOR", "Noor Smith", "hi")
	if got := pairs(t, e, ""); got != "" {
		t.Errorf("two persons = %q", got)
	}
	if got := pairs(t, e, noor); !strings.HasPrefix(got, wrote) {
		t.Errorf("for one of two = %q", got)
	}
	Must(e.DismissMergeSuggestion(ctx, &v1.DismissMergeSuggestionRequest{PersonId: noor, OtherPersonId: number}))(t)
	if got := pairs(t, e, noor); got != "Noor Haddad < s.haddad@studio.example: same family name" {
		t.Errorf("after the answer of the user = %q", got)
	}
}

func TestMergeOfManyAndItsPreview(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	sms := e.Receive("sms", "+33600000009", "", "two")
	mail := e.Receive("email", "noor@studio.example", "Noor", "three")
	p := Must(e.PreviewMerge(ctx, &v1.PreviewMergeRequest{KeepPersonId: noor, PersonIds: []string{sms, mail}, Limit: 2}))(t).Chat
	if got := bodies(p.Messages); got != "two|three" || !p.HasMore || p.Person.Name != "Noor Haddad" || len(p.Person.Identities) != 3 {
		t.Errorf("preview = %q, %v", got, p.Person)
	}
	if p.DefaultNetwork != "email" || p.DefaultIdentityId != identity(t, e, mail, "email") {
		t.Errorf("the next message goes to %s, %s", p.DefaultNetwork, p.DefaultIdentityId)
	}
	if got := bodies(chat(t, e, noor).Messages); got != "one" {
		t.Errorf("the preview changed the chat: %q", got)
	}
	merges := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms, MorePersonIds: []string{mail}}))(t)
	if len(merges.MergeIds) != 2 || merges.MergeId != merges.MergeIds[0] {
		t.Errorf("merges = %v", merges)
	}
	if got := bodies(chat(t, e, noor).Messages); got != "one|two|three" {
		t.Errorf("chat = %q", got)
	}
	for _, id := range slices.Backward(merges.MergeIds) {
		Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: id}))(t)
	}
	for person, want := range map[string]string{noor: "one", sms: "two", mail: "three"} {
		if got := bodies(chat(t, e, person).Messages); got != want {
			t.Errorf("after the undo = %q, want %q", got, want)
		}
	}
	// A merge of many is complete or does not exist.
	_, err := e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms, MorePersonIds: []string{missing}})
	wantCode(t, err, connect.CodeNotFound)
	if got := bodies(chat(t, e, sms).Messages); got != "two" {
		t.Errorf("a refused merge changed the chat: %q", got)
	}
}

func TestSplitOneAddress(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	split := func(person, network string) string {
		t.Helper()
		return Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: person, IdentityId: identity(t, e, person, network)}))(t).PersonId
	}
	_, err := e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: noor, IdentityId: identity(t, e, noor, "telegram")})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// The split of exactly one merge gives the old person back.
	sms := e.Receive("sms", "+33600000009", "Noor H", "two")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms}))(t)
	if got := split(noor, "sms"); got != sms || bodies(chat(t, e, sms).Messages) != "two" || bodies(chat(t, e, noor).Messages) != "one" {
		t.Errorf("the old person is %s, want %s", got, sms)
	}

	// A person with two addresses from one merge has no old person for one of them.
	mail := e.Receive("email", "noor@studio.example", "Noor", "three")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sms, MergePersonId: mail}))(t)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms}))(t)
	work := Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Work"}))(t).Topic.Id
	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: noor, Network: "email", TopicId: work}))(t)
	own := split(noor, "email")
	if own == mail || own == noor {
		t.Errorf("the new person is %s", own)
	}
	c := chat(t, e, own)
	if bodies(c.Messages) != "three" || c.Person.Name != "Noor" || len(c.TopicRules) != 1 {
		t.Errorf("new chat = %v", c)
	}
	// The undo of the merge does not take the address back.
	merges := Must(e.ListMerges(ctx, &v1.ListMergesRequest{}))(t).Merges
	if len(merges) != 1 {
		t.Fatalf("merges = %v", merges)
	}
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merges[0].Id}))(t)
	if got := bodies(chat(t, e, sms).Messages) + " " + bodies(chat(t, e, own).Messages); got != "two three" {
		t.Errorf("after the undo = %q", got)
	}
}

func TestSplitOfTheFirstAddress(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	sms := e.Receive("sms", "+33600000009", "", "two")
	mail := e.Receive("email", "noor@studio.example", "Noor", "three")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms, MorePersonIds: []string{mail}}))(t)
	own := Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: noor, IdentityId: identity(t, e, noor, "telegram")}))(t).PersonId
	if got := bodies(chat(t, e, own).Messages) + " " + bodies(chat(t, e, noor).Messages); got != "one two|three" {
		t.Errorf("chats = %q", got)
	}
	// Each undo that stays leaves an address for the person.
	for _, m := range Must(e.ListMerges(ctx, &v1.ListMergesRequest{}))(t).Merges {
		Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: m.Id}))(t)
	}
	if got := bodies(chat(t, e, noor).Messages); got != "two" {
		t.Errorf("after the undo = %q", got)
	}
	// The user said that these are two chats, so no suggestion comes for them.
	if got := pairs(t, e, ""); got != "" {
		t.Errorf("suggestions = %q", got)
	}
}

func TestSplitOfAHiddenChatStaysHidden(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	a := e.Receive("telegram", "@a", "Ada", "one")
	b := e.Receive("sms", "+33600000009", "", "two")
	c := e.Receive("email", "a@b.example", "Ada", "three")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: b, MergePersonId: c}))(t)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b}))(t)
	one := identity(t, e, a, "sms")
	open := unlocked(t, e)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: a}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	own := Must(e.SplitPerson(open, &v1.SplitPersonRequest{PersonId: a, IdentityId: one}))(t).PersonId
	if chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats; len(chats) != 0 {
		t.Errorf("a hidden chat shows: %v", chats)
	}
	_, err := e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: own})
	wantCode(t, err, connect.CodePermissionDenied)
}

// flagsOf is what silences and protects the chat of a person or of a team.
func flagsOf(ctx context.Context, t *testing.T, e *Env, id string) string {
	t.Helper()
	for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
		if c.GetPersonId() == id || c.GetTeamId() == id {
			return fmt.Sprintf("muted %t, archived %t, assistant %d, limit %s", c.Flags.Muted, c.Flags.Archived, c.Options.Assistant, c.Options.AssistantLimit)
		}
	}
	return "hidden"
}

func setLevel(ctx context.Context, t *testing.T, e *Env, person string, level v1.AssistantLevel) {
	t.Helper()
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{Assistant: level}}))(t)
}

func TestASplitKeepsTheSilenceAndTheAssistantLevel(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	sms := e.Receive("sms", "+33600000009", "Noor H", "two")
	mail := e.Receive("email", "noor@studio.example", "Noor", "three")
	// The old person has a high level, which the user gave before the merge.
	setLevel(ctx, t, e, sms, v1.AssistantLevel_ASSISTANT_LEVEL_ALONE)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: mail, MergePersonId: noor}))(t)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: mail, MergePersonId: sms}))(t)
	limited := &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF, AssistantLimit: "Only the time"}
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: mail}, Options: limited}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: mail}, Flags: &v1.ChatFlags{Muted: true, Archived: true, Pinned: true}}))(t)
	split := func(network string) string {
		return Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: mail, IdentityId: identity(t, e, mail, network)}))(t).PersonId
	}
	want := "muted true, archived true, assistant 1, limit Only the time"
	// The address with no merge of its own gets a new person, and the phone number its old one.
	for _, network := range []string{"email", "sms"} {
		if got := flagsOf(ctx, t, e, split(network)); got != want {
			t.Errorf("the chat of %s = %s", network, got)
		}
	}
	if got := flagsOf(ctx, t, e, mail); got != want {
		t.Errorf("the chat that stays = %s", got)
	}
}

// The limits of all the chats stay, so the assistant never says more than before.
func TestAMergeKeepsTheLimitsOfTheAssistant(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sms := e.Receive("sms", "+33600000009", "Noor H", "one")
	chat := e.Receive("telegram", "@noorh", "Noor Haddad", "two")
	mail := e.Receive("email", "noor@studio.example", "Noor", "three")
	limit := func(person, text string) {
		t.Helper()
		o := &v1.ChatOptions{AssistantLimit: text}
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o}))(t)
	}
	has := func(person, want string) {
		t.Helper()
		if got := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Options.AssistantLimit; got != want {
			t.Errorf("limit = %q, want %q", got, want)
		}
	}
	limit(chat, "Only say you will call")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sms, MergePersonId: chat}))(t)
	has(sms, "Only say you will call")
	limit(mail, "Only the time")
	id := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sms, MergePersonId: mail}))(t).MergeId
	has(sms, "Only say you will call; Only the time")
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: id}))(t)
	has(mail, "Only say you will call; Only the time")
}

// The address book merges two chats without a question.
func TestAMergeNeverRaisesTheAssistantLevel(t *testing.T) {
	t.Parallel()
	const none, off, alone = v1.AssistantLevel_ASSISTANT_LEVEL_UNSPECIFIED, v1.AssistantLevel_ASSISTANT_LEVEL_OFF, v1.AssistantLevel_ASSISTANT_LEVEL_ALONE
	for _, c := range []struct{ everywhere, sms, email, want v1.AssistantLevel }{
		{alone, none, off, off},
		{alone, off, none, off},
		{none, alone, none, off},
		{none, alone, alone, alone},
		{alone, none, none, none},
	} {
		e, ctx := Start(t), t.Context()
		setAssistant(t, e, &v1.AssistantSettings{Level: c.everywhere})
		bob := e.Receive("sms", "+33600000003", "Bob", "by sms")
		mail := e.Receive("email", "bob@chen.example", "R. C.", "by email")
		for person, level := range map[string]v1.AssistantLevel{bob: c.sms, mail: c.email} {
			setLevel(ctx, t, e, person, level)
		}
		Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
		one := chat(t, e, bob)
		if len(one.Messages) != 2 || one.Options.Assistant != c.want {
			t.Errorf("%v: %d messages, level %v", c, len(one.Messages), one.Options.Assistant)
		}
	}
}

// A translation gives a message to the model, so a split must not start one.
func TestASplitStartsNoTranslation(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	sms := e.Receive("sms", "+33600000009", "Noor H", "two")
	choose := func(person string, o *v1.ChatOptions) {
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o}))(t)
	}
	draft := v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT
	choose(sms, &v1.ChatOptions{TranslateInto: "German", Assistant: draft})
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms}))(t)
	choose(noor, &v1.ChatOptions{TranslateInto: core.NoTranslation})
	own := Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: noor, IdentityId: identity(t, e, noor, "sms")}))(t).PersonId
	o := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: own}))(t).Options
	if o.TranslateInto != core.NoTranslation || o.Assistant != draft {
		t.Errorf("the options of the new chat = %v", o)
	}
}

// A group with the same people is hidden with the first one, without a flag.
func TestAHiddenTeamStaysHiddenAfterASplit(t *testing.T) {
	t.Parallel()
	for _, undo := range []bool{false, true} {
		e := Start(t)
		ctx := t.Context()
		one := groupOf(t, e, "Office", "U0CAROL", "U0ERIN")
		carol, erin := personOf(t, e, "U0CAROL"), personOf(t, e, "U0ERIN")
		more := e.Receive("telegram", "@carol", "Carol", "hi")
		merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: carol, MergePersonId: more}))(t).MergeId
		two := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Second", AcceptRelay: true, Members: []*v1.TeamMemberInput{
			{PersonId: carol, Network: "telegram"}, {PersonId: erin},
		}}))(t).Team.Id
		open := unlocked(t, e)
		Must(e.Pool.Exec(ctx, "DELETE FROM chat_flags"))(t)
		Must(e.Pool.Exec(ctx, "INSERT INTO chat_flags (owner_id, chat_id, hidden, options) VALUES ('me', $1, true, '{\"assistant\": \"ASSISTANT_LEVEL_OFF\"}')", min(one, two)))(t)
		if undo {
			Must(e.UndoMerge(open, &v1.UndoMergeRequest{MergeId: merge}))(t)
		} else {
			Must(e.SplitPerson(open, &v1.SplitPersonRequest{PersonId: carol, IdentityId: identity(t, e, carol, "slack")}))(t)
		}
		for _, id := range []string{one, two} {
			if got := flagsOf(ctx, t, e, id); got != "hidden" {
				t.Errorf("undo %t: a hidden team shows: %s", undo, got)
			}
			if got := flagsOf(open, t, e, id); got != "muted false, archived false, assistant 1, limit " {
				t.Errorf("undo %t: after the unlock = %s", undo, got)
			}
		}
	}
}

// Many persons without a name have many messages, and a new one writes a name.
func TestANewNumberIsReadAfterManyMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	e.Receive("telegram", "@noorh", "Noor Haddad", "hey")
	shop := e.Receive("sms", "+33600000008", "", "Your code is 1")
	Must(e.Pool.Exec(t.Context(), `INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, external_id, body, sent_at)
		SELECT 'old' || n, m.owner_id, m.conversation_id, m.sender_identity_id, 'old' || n, 'Your code is ' || n, m.sent_at - interval '1 day'
		FROM message m JOIN identity i ON i.id = m.sender_identity_id, generate_series(1, 1000) n WHERE i.person_id = $1`, shop))(t)
	e.Receive("sms", "+33600000009", "", "It is Noor. This is my new number.")
	if got := pairs(t, e, ""); got != "Noor Haddad < +33600000009: Noor wrote: “It is Noor.”" {
		t.Errorf("suggestions = %q", got)
	}
}
