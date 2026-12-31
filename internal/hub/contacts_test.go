package hub_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/contacts"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func reasons(t *testing.T, e *Env) []string {
	t.Helper()
	var out []string
	for _, s := range Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{}))(t).Suggestions {
		out = append(out, s.Reason)
	}
	return out
}

func TestAContactIsOneChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "by sms")
	mail := e.Receive("email", "bob@chen.example", "R. C.", "by email")
	e.Receive("email", "emma@example.com", "Emma", "alone in her contact")
	if got := reasons(t, e); len(got) != 0 {
		t.Fatalf("suggestions without contacts = %v", got)
	}
	if n := Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t).Count; n != 2 {
		t.Errorf("%d contacts", n)
	}
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t) // It replaces, and adds nothing.
	if c := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t); !c.Available || c.Count != 2 || c.ImportedAt == nil {
		t.Errorf("contacts = %v", c)
	}
	if n := len(chat(t, e, bob).Messages); n != 2 {
		t.Errorf("the chat has %d messages", n)
	}
	// An address that writes later goes to the same chat.
	e.Receive("whatsapp", "+33600000003", "Bobby", "by WhatsApp")
	if n := len(chat(t, e, bob).Messages); n != 3 {
		t.Errorf("the chat has %d messages after a new address", n)
	}

	// The user splits them, so they stay apart. The suggestion does not come back.
	merges := Must(e.ListMerges(ctx, &v1.ListMergesRequest{}))(t).Merges
	if len(merges) != 1 {
		t.Fatalf("merges = %v", merges)
	}
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merges[0].Id}))(t)
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	if n := len(chat(t, e, mail).Messages); n != 1 || len(reasons(t, e)) != 0 {
		t.Errorf("after the split, the chat has %d messages: %v", n, reasons(t, e))
	}
}

func TestContactsDoNotMergeEverybody(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	mum := e.Receive("sms", "+33600000051", "Mum", "hi")
	dad := e.Receive("email", "dad@example.com", "Dad", "hi")
	bob := e.Receive("sms", "+33600000003", "Bob", "hi")
	secret := e.Receive("email", "bob@chen.example", "R. C.", "hi")
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: secret}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	card := func(name, phone, email string) *v1.ImportedContact {
		return &v1.ImportedContact{Name: name, Phones: []string{phone}, Emails: []string{email}}
	}
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{
		card("Mum", "+33600000051", "mum@example.com"), card("Dad", "+33600000051", "dad@example.com"), // The number of the family.
		card("Robert Chen", "+33600000003", "bob@chen.example"), // One of the chats is hidden.
	}}))(t)
	e.Receive("whatsapp", "+33600000051", "Home", "who am I")
	for _, person := range []string{mum, dad, bob} {
		if n := len(chat(t, e, person).Messages); n != 1 {
			t.Errorf("%s has %d messages", title(t, e, person), n)
		}
	}
	if got := Must(e.ListMerges(ctx, &v1.ListMergesRequest{}))(t).Merges; len(got) != 0 {
		t.Errorf("merges = %v", got)
	}
}

func TestDeletedContactsSuggestNothing(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "by sms")
	e.Receive("email", "bob@chen.example", "R. C.", "by email")
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	Must(e.DeleteContacts(ctx, &v1.DeleteContactsRequest{}))(t)
	if got := reasons(t, e); len(got) != 0 {
		t.Errorf("suggestions = %v", got)
	}
}

func TestContactsRefused(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	_, err := e.ImportContacts(t.Context(), &v1.ImportContactsRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if Must(e.GetContacts(t.Context(), &v1.GetContactsRequest{}))(t).Available {
		t.Error("contacts are available without an address book")
	}
	e.Contacts = func(context.Context, bool) (contacts.Book, error) { return contacts.Book{}, contacts.ErrDenied }
	e.Restart()
	_, err = e.ImportContacts(t.Context(), &v1.ImportContactsRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestAnAutomaticImportAsksNothing(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	var asked []bool
	e.Contacts = func(ctx context.Context, asks bool) (contacts.Book, error) {
		asked = append(asked, asks)
		return contacts.Simulated(ctx, asks)
	}
	e.Restart()
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Automatic: true}))(t)
	if !slices.Equal(asked, []bool{true, false}) {
		t.Errorf("questions = %v", asked)
	}
}

// The phone saves the new contact, and the next import brings it back.
func TestANewContactComesBackFromThePhone(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000071", "+33600000071", "hi")
	r := &v1.SaveContactRequest{Contact: contact("Inès", "Carrel", "+33600000071", "ines@carrel.example"), Key: []byte("form")}
	r.Contact.Note = "the flat"
	first := Must(e.SaveContact(ctx, r))(t).Contact
	if again := Must(e.SaveContact(ctx, r))(t).Contact; !proto.Equal(first, again) {
		t.Errorf("a repeated request made %v after %v", again, first)
	}
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Region: "FR", Contacts: []*v1.ImportedContact{
		{Name: "Carrel Inès", Phones: []string{"06 00 00 00 71"}, Emails: []string{"ines@carrel.example"}},
	}}))(t)
	e.Receive("email", "ines@carrel.example", "I. C.", "by email")
	list := Must(e.ListContacts(ctx, &v1.ListContactsRequest{}))(t).Contacts
	if len(list) != 1 || list[0].Id != first.Id || list[0].Note != "the flat" {
		t.Errorf("contacts = %v", list)
	}
	chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats
	if len(chats) != 1 || chats[0].Title != "Inès Carrel" {
		t.Errorf("chats = %v", chats)
	}
	// Each form has its own key.
	r.Key, r.Contact = []byte("other form"), contact("Zoé", "", "+33600000072")
	Must(e.SaveContact(ctx, r))(t)
	wantNames(t, e, "", "Inès Carrel: +33600000071 ines@carrel.example", "Zoé: +33600000072")
}

// The app of a device gives a new contact to other programs, so it must know.
func TestSaveContactTellsAHiddenChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	open := unlocked(t, e)
	e.Receive("sms", "+33600000951", "Lou", "hi")
	Must(e.SetChatFlags(t.Context(), &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Lou")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	// The list of the open space does not have this chat.
	work, _ := newSpaces(t, e)
	openSpace(t.Context(), t, e, work.Id)
	for number, want := range map[string]bool{"+33600000951": true, "+33600000952": false} {
		if r := Must(e.SaveContact(open, &v1.SaveContactRequest{Contact: contact("New", "", number)}))(t); r.Hidden != want {
			t.Errorf("%s is hidden = %v, want %v", number, r.Hidden, want)
		}
	}
}

func contact(first, last string, addresses ...string) *v1.Contact {
	c := &v1.Contact{FirstName: first, LastName: last}
	for _, a := range addresses {
		if strings.Contains(a, "@") {
			c.Emails = append(c.Emails, a)
		} else {
			c.Phones = append(c.Phones, a)
		}
	}
	return c
}

// names returns "First Last: addresses" for each contact.
func names(t *testing.T, e *Env, person string) []string {
	t.Helper()
	var out []string
	for _, c := range Must(e.ListContacts(t.Context(), &v1.ListContactsRequest{PersonId: person}))(t).Contacts {
		out = append(out, strings.TrimSpace(c.FirstName+" "+c.LastName)+": "+strings.Join(append(c.Phones, c.Emails...), " "))
	}
	return out
}

func wantNames(t *testing.T, e *Env, person string, want ...string) {
	t.Helper()
	if got := names(t, e, person); !slices.Equal(got, want) {
		t.Errorf("contacts = %q, want %q", got, want)
	}
}

func title(t *testing.T, e *Env, person string) string {
	t.Helper()
	return chat(t, e, person).Person.Name
}

func TestDevicesGiveTheirContacts(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	give := func(source v1.ContactSource, list ...*v1.ImportedContact) int32 {
		t.Helper()
		return Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: source, Region: "FR", Contacts: list}))(t).Count
	}
	card := func(name string, phones ...string) *v1.ImportedContact {
		return &v1.ImportedContact{Name: name, Phones: phones}
	}
	phone, mac, added := v1.ContactSource_CONTACT_SOURCE_PHONE, v1.ContactSource_CONTACT_SOURCE_MAC, v1.ContactSource_CONTACT_SOURCE_ADDED
	if n := give(phone, card("Ana Lopez", "06 00 00 00 10"), card("Nobody"), card("Short", "12"), card("Old", "06 00 00 00 11")); n != 2 {
		t.Errorf("%d contacts", n)
	}
	// The new address book of the phone replaces the old one, and the Mac has its own.
	give(phone, card("Ana Lopez", "06 00 00 00 10"))
	give(mac, card("ana lopez", "+33600000010"), card("Zoé", "06 00 00 00 12"))
	wantNames(t, e, "", "Ana Lopez: +33600000010", "Zoé: +33600000012")
	// A file adds, and the same file again changes only its own contacts.
	give(added, card("Bob", "06 00 00 00 13"), card("Cleo", "06 00 00 00 14"))
	give(added, card("Bobby", "06 00 00 00 13"))
	wantNames(t, e, "", "Ana Lopez: +33600000010", "Bobby: +33600000013", "Cleo: +33600000014", "Zoé: +33600000012")
	c := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t)
	if c.Available || c.Count != 5 {
		t.Errorf("contacts = %v", c)
	}
	var sources []v1.ContactSource
	for _, i := range c.Imports {
		sources = append(sources, i.Source)
	}
	if !slices.Equal(sources, []v1.ContactSource{phone, mac, added}) || !proto.Equal(c.Imports[2].At, c.ImportedAt) {
		t.Errorf("imports = %v, the last one at %v", c.Imports, c.ImportedAt)
	}
	// A device knows its own import by its name.
	for _, device := range []string{"laptop", "desktop"} {
		Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: mac, Device: device, Contacts: []*v1.ImportedContact{card("Zoé", "+33600000012")}}))(t)
		if last := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t).Imports[2]; last.Source != mac || last.Device != device {
			t.Errorf("last import = %v, want the one of %s", last, device)
		}
	}
	give(mac, card("ana lopez", "+33600000010"), card("Zoé", "06 00 00 00 12"))
	// A phone that hides its contacts does not remove the ones from before.
	for _, list := range [][]*v1.ImportedContact{nil, {card("Nobody")}} {
		_, err := e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: phone, Contacts: list})
		wantCode(t, err, connect.CodeFailedPrecondition)
	}
	if c := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t); c.Count != 5 {
		t.Errorf("%d contacts after an empty address book", c.Count)
	}
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Mine", "", "+33600000015")}))(t)
	Must(e.DeleteContacts(ctx, &v1.DeleteContactsRequest{}))(t)
	wantNames(t, e, "", "Mine: +33600000015")
	if c := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t); c.Count != 0 || c.ImportedAt != nil {
		t.Errorf("contacts = %v", c)
	}
}

// A browser in English says "US", but the user has a French number.
func TestLocalNumbersOfTheContacts(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "sms", Address: "+33600000001"}))(t)
	r := Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_ADDED, Region: "US", Contacts: []*v1.ImportedContact{
		{Name: "Ana", Phones: []string{"06 00 00 00 10"}},
		{Name: "Zoé", Phones: []string{"(212) 736-5000"}},
		{Name: "Short", Phones: []string{"12"}},
	}}))(t)
	if r.Count != 2 || r.LeftOut != 1 {
		t.Errorf("answer = %v", r)
	}
	wantNames(t, e, "", "Ana: +33600000010", "Zoé: +12127365000")
}

// A French number can also be a German one, and an account in Germany changes
// nothing for the phone book of a French phone.
func TestThePhoneKnowsTheCountryOfItsContacts(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "sms", Address: "+4915112345678"}))(t)
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Region: "FR", Contacts: []*v1.ImportedContact{
		{Name: "Mum", Phones: []string{"06 12 34 56 78"}},
		{Name: "Uncle", Phones: []string{"0151 23456789"}}, // Not a number of France.
	}}))(t)
	wantNames(t, e, "", "Mum: +33612345678", "Uncle: +4915123456789")
}

// A proxy ends a request after one minute.
func TestTenThousandContacts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	bob := e.Receive("sms", "+33612340000", "Bob", "by sms")
	e.Receive("email", "bob@chen.example", "R. C.", "by email")
	book := make([]*v1.ImportedContact, 10_000)
	for i := range book {
		book[i] = &v1.ImportedContact{Name: fmt.Sprintf("Person %d", i), Phones: []string{fmt.Sprintf("06 1234 %04d", i)}}
	}
	book[0].Emails = []string{"bob@chen.example"}
	for range 2 { // The second time replaces all the contacts.
		if n := Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Region: "FR", Contacts: book}))(t).Count; n != 10_000 {
			t.Errorf("%d contacts came", n)
		}
	}
	if n := len(names(t, e, "")); n != 10_000 {
		t.Errorf("%d contacts", n)
	}
	if n := len(chat(t, e, bob).Messages); n != 2 {
		t.Errorf("the chat has %d messages", n)
	}
}

func TestAnAddressIsTooLongForTheIndex(t *testing.T) {
	t.Parallel()
	e := Start(t)
	var long strings.Builder // A text that repeats itself is short in the database.
	for i := range 3000 {
		fmt.Fprintf(&long, "%d-", i*7919)
	}
	Must(e.ImportContacts(t.Context(), &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{
		{Name: "Ana", Phones: []string{"+33600000010"}, Emails: []string{long.String() + "@example.com"}},
		{Name: "Bob", Phones: []string{"+33600000011", "+" + long.String()}},
	}}))(t)
	wantNames(t, e, "", "Ana: +33600000010", "Bob: +33600000011")
}

// A contact names a person who has only a number. The networks never get this name.
func TestContactsNameThePersons(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	number := e.Receive("whatsapp", "+33600000021", "+33600000021", "who am I")
	named := e.Receive("sms", "+33600000022", "Bob", "I have a name")
	mail := e.Receive("email", "zoe@example.com", "zoe@example.com", "by email")
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{
		{Name: "Secret Plumber", Phones: []string{"+33600000021"}},
		{Name: "Robert", Phones: []string{"+33600000022"}},
		{Name: "Zoé", Emails: []string{"Zoe@example.com"}},
		{Name: "Later", Phones: []string{"+33600000023"}},
		{Phones: []string{"+33600000024"}},
	}}))(t)
	later := e.Receive("sms", "+33600000023", "", "a new person")
	nobody := e.Receive("sms", "+33600000024", "", "a card without a name")
	for id, want := range map[string]string{number: "Secret Plumber", named: "Bob", mail: "Zoé", later: "Later", nobody: "+33600000024"} {
		if got := title(t, e, id); got != want {
			t.Errorf("name = %q, want %q", got, want)
		}
	}
	// The name of the network comes later, and the contact stays.
	news := notifications(t, e)
	if e.Receive("whatsapp", "+33600000021", "Jo", "again"); title(t, e, number) != "Secret Plumber" {
		t.Errorf("name = %q", title(t, e, number))
	}
	if n := news(); len(n) != 1 || n[0].Notification.Title != "Secret Plumber" {
		t.Errorf("notifications = %v", n)
	}
	e.Receive("telegram", "@dan", "Dan", "hi")
	r := &v1.PreviewTeamRequest{Name: "House", Members: []*v1.TeamMemberInput{{PersonId: number}, {PersonId: personOf(t, e, "Dan")}}}
	p := Must(e.PreviewTeam(ctx, r))(t)
	if len(p.Notices) == 0 {
		t.Fatal("the team is not a relay")
	}
	Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: r.Name, Members: r.Members, AcceptRelay: true}))(t)
	m := last(t, e, number).Id
	Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: m, SayAuthor: true, Targets: []*v1.ForwardTarget{{PersonId: r.Members[1].PersonId, Network: "telegram"}}}))(t)
	e.Eventually("two notices and a copy", func() bool { return len(e.Sent()) == 3 })
	for _, s := range e.Sent() {
		if strings.Contains(s, "Plumber") {
			t.Errorf("a network got a name of the contacts: %s", s)
		}
	}
}

func TestSaveContact(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	save := func(c *v1.Contact, person string) *v1.Contact {
		t.Helper()
		return Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: c, PersonId: person, Region: "FR"}))(t).Contact
	}
	start := func(phone, network string) string {
		t.Helper()
		return Must(e.StartChat(ctx, &v1.StartChatRequest{Phone: phone, Network: network}))(t).PersonId
	}

	// A new contact has no chat. Its first chat gets the name, and a second
	// number goes to the same person.
	c := save(contact(" Inès ", "Carrel", "06 00 00 00 31", "+33 6 00 00 00 32", "Ines@Carrel.example"), "")
	if !c.MadeHere || len(c.PersonIds) != 0 {
		t.Errorf("contact = %v", c)
	}
	wantNames(t, e, "", "Inès Carrel: +33600000031 +33600000032 ines@carrel.example")
	if n := len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats); n != 0 {
		t.Errorf("%d chats", n)
	}
	ines := start("+33600000031", "whatsapp")
	if start("+33600000032", "sms") != ines || title(t, e, ines) != "Inès Carrel" {
		t.Errorf("the contact has two chats, or the name %q", title(t, e, ines))
	}
	mail := Must(e.StartChat(ctx, &v1.StartChatRequest{Email: " Ines@carrel.example", Network: "email"}))(t)
	if mail.PersonId != ines || mail.AccountId == "" {
		t.Errorf("the email address = %v", mail)
	}
	if ids := chat(t, e, ines).Person.Identities; len(ids) != 3 || ids[0].Phone != "+33600000031" || ids[2].Email != "ines@carrel.example" {
		t.Errorf("identities = %v", ids)
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: ines, Network: "email", Body: "hello"}))(t)
	e.Eventually("the mail", func() bool { return len(e.Sent()) == 1 })

	// A change names the person again, and an address can leave.
	c.LastName, c.Phones, c.Note = "Martin", c.Phones[:1], "the flat"
	c = save(c, "")
	if title(t, e, ines) != "Inès Martin" || c.Note != "the flat" || len(c.PersonIds) != 1 {
		t.Errorf("contact = %v, name %q", c, title(t, e, ines))
	}
	wantNames(t, e, ines, "Inès Martin: +33600000031 ines@carrel.example")

	// A contact from the page of a person needs no address. It stays after a merge.
	slack := e.Receive("slack", "U0ZOE", "zoe.k", "hi")
	save(contact("Zoé", "Klein"), slack)
	bob := e.Receive("sms", "+33600000033", "Bob", "hi")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: bob, MergePersonId: slack}))(t)
	wantNames(t, e, bob, "Zoé Klein: ")

	// The number of a family names no second person.
	save(contact("Home", "", "+33600000031"), "")
	if title(t, e, ines) != "Inès Martin" {
		t.Errorf("name = %q", title(t, e, ines))
	}
	// A contact with the number of one person names this person.
	eve := e.Receive("sms", "+33600000034", "eve_84", "hi")
	save(contact("Eve", "", "+33600000034"), "")
	if title(t, e, eve) != "Eve" {
		t.Errorf("name = %q", title(t, e, eve))
	}

	// A change of an imported contact is a new contact. The import stays below it.
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	list := Must(e.ListContacts(ctx, &v1.ListContactsRequest{}))(t).Contacts
	i := slices.IndexFunc(list, func(c *v1.Contact) bool { return c.FirstName == "Robert" })
	robert := list[i]
	if robert.MadeHere || robert.LastName != "Chen" {
		t.Errorf("contact = %v", robert)
	}
	_, err := e.DeleteContact(ctx, &v1.DeleteContactRequest{ContactId: robert.Id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	robert.FirstName = "Bobby"
	mine := save(robert, "")
	if got := strings.Join(names(t, e, ""), "\n"); !strings.Contains(got, "Bobby Chen: +33600000003") || strings.Contains(got, "Robert") {
		t.Errorf("contacts = %s", got)
	}
	Must(e.DeleteContact(ctx, &v1.DeleteContactRequest{ContactId: mine.Id}))(t)
	if got := strings.Join(names(t, e, ""), "\n"); !strings.Contains(got, "Robert Chen") || strings.Contains(got, "Bobby") {
		t.Errorf("contacts = %s", got)
	}
}

func TestHiddenContacts(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000041", "Bob", "hi")
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Bob", "Secret", "+33600000041", "bob@secret.example")}))(t)
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Ana", "", "+33600000042")}))(t)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	wantNames(t, e, "", "Ana: +33600000042")
	// The hidden chat also has the address that only the contact knows.
	_, err := e.StartChat(ctx, &v1.StartChatRequest{Email: "bob@secret.example", Network: "email"})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Who", "", "+33600000041")})
	wantCode(t, err, connect.CodePermissionDenied)
}
