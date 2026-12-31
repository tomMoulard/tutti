package hub_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// picture is a small picture with one color.
func picture(t *testing.T, gray uint8) []byte {
	t.Helper()
	m := image.NewGray(image.Rect(0, 0, 32, 32))
	for i := range m.Pix {
		m.Pix[i] = gray
	}
	return encoded(t, m)
}

func sized(t *testing.T, width, height int) []byte {
	t.Helper()
	return encoded(t, image.NewGray(image.Rect(0, 0, width, height)))
}

func encoded(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// gray returns the color of the photo of a person or a team, or -1.
func gray(ctx context.Context, t *testing.T, e *Env, id string) int {
	t.Helper()
	for _, p := range Must(e.ListPhotos(ctx, &v1.ListPhotosRequest{}))(t).Photos {
		if p.GetPersonId()+p.GetTeamId() != id {
			continue
		}
		got := Must(e.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{p.PhotoId}}))(t).Photos
		if len(got) == 0 {
			return -1 // It changed just now.
		}
		m, _, err := image.Decode(bytes.NewReader(got[0].Data))
		if err != nil || m.Bounds().Dx() != 32 {
			t.Fatalf("photo = %v", err)
		}
		return int(color.GrayModel.Convert(m.At(9, 9)).(color.Gray).Y)
	}
	return -1
}

func wantGray(t *testing.T, e *Env, id string, want int) {
	t.Helper()
	e.Eventually("the photo", func() bool {
		got := gray(t.Context(), t, e, id)
		return got >= want-2 && got <= want+2
	})
}

func setProfile(t *testing.T, e *Env, network, address string, data []byte) {
	t.Helper()
	Must(e.Fake.SetProfilePhoto(t.Context(), &v1.SetProfilePhotoRequest{Network: network, Address: address, Data: data}))(t)
}

func choices(t *testing.T, e *Env, person string) *v1.ListPhotoChoicesResponse {
	t.Helper()
	return Must(e.ListPhotoChoices(t.Context(), &v1.ListPhotoChoicesRequest{PersonId: person}))(t)
}

func blobs(t *testing.T, e *Env) (n int) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM blob").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPhotoOfTheNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 100))
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	wantGray(t, e, person, 100)

	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 200))
	wantGray(t, e, person, 200)
	if n := blobs(t, e); n != 1 {
		t.Errorf("%d pictures, the old one stays", n)
	}
	// A problem of the network and an equal photo change nothing.
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "no network"}))(t)
	old := func(since string) bool {
		var ok bool
		err := e.Pool.QueryRow(t.Context(), "SELECT checked_at > now() - $1::interval FROM photo WHERE blob_id IS NOT NULL", since).Scan(&ok)
		return err == nil && !ok
	}
	again := func() {
		t.Helper()
		if _, err := e.Pool.Exec(t.Context(), "UPDATE photo SET checked_at = 'epoch'"); err != nil {
			t.Fatal(err)
		}
		receive(t, e, alice("again"))
		e.Eventually("a new look", func() bool { return !old("7 days") })
	}
	again()
	if !old("1 day") {
		t.Error("the next try after a problem is as late as after an answer")
	}
	wantGray(t, e, person, 200)
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: "whatsapp"}))(t)
	again()
	wantGray(t, e, person, 200)

	// A file that is not a picture is no photo.
	setProfile(t, e, "whatsapp", "+33600000002", []byte("hello"))
	e.Eventually("no photo", func() bool { return gray(t.Context(), t, e, person) == -1 && blobs(t, e) == 0 })
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 50))
	wantGray(t, e, person, 50)
	setProfile(t, e, "whatsapp", "+33600000002", nil)
	e.Eventually("no photo", func() bool { return gray(t.Context(), t, e, person) == -1 && blobs(t, e) == 0 })
	if _, err := e.Fake.SetProfilePhoto(t.Context(), &v1.SetProfilePhotoRequest{Network: "email", Address: "a@b.c"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("email: %v", err)
	}
	if _, err := e.Fake.SetProfilePhoto(t.Context(), &v1.SetProfilePhotoRequest{Network: "fax"}); err == nil {
		t.Error("fax has photos")
	}
}

func TestPhotosOfAGroup(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}, {Address: "@eve", Name: "Eve"}}}))(t).GroupId
	setProfile(t, e, "telegram", group, picture(t, 60))
	setProfile(t, e, "telegram", "@eve", picture(t, 90))
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: group, Body: "Sunday?"})
	team := chatOf(t, e, "Climbing").GetTeamId()
	wantGray(t, e, team, 60)
	var eve string
	for _, m := range Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Teams[0].Members {
		if m.Name == "Eve" {
			eve = m.PersonId
		}
	}
	wantGray(t, e, eve, 90)

	// The lists tell whose photo to show.
	question, first := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0ZOE", FromName: "Zoe", Body: "Lunch?"})
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0ZOE", Body: "At noon", ReplyTo: first.ExternalId})
	zoe := personOf(t, e, "Zoe")
	for _, a := range Must(e.ListActivity(ctx, &v1.ListActivityRequest{}))(t).Items {
		if a.Name == "Zoe" && a.SenderId != zoe {
			t.Errorf("activity = %v", a)
		}
	}
	for _, m := range Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: zoe}))(t).Messages {
		if m.Id == question && (len(m.Thread.GetPersonIds()) != 1 || m.Thread.PersonIds[0] != zoe) {
			t.Errorf("thread = %v", m.Thread)
		}
	}
}

func TestPhotoOfTheContacts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	receive(t, e, carol("hello"))
	person := personOf(t, e, "Alice")
	book := func(photos ...[]byte) {
		t.Helper()
		in := []*v1.ImportedContact{{Name: "Alice", Phones: []string{"+33600000002"}}, {Name: "Zoe", Phones: []string{"+33600000009"}}, {Name: "Bad", Phones: []string{"+33600000008"}, Photo: []byte("text")}}
		for i, p := range photos {
			in[i].Photo = p
		}
		Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: in}))(t)
	}
	photoIDs := func() map[string]string {
		out := map[string]string{}
		for _, c := range Must(e.ListContacts(ctx, &v1.ListContactsRequest{}))(t).Contacts {
			out[c.FirstName] = c.PhotoId
		}
		return out
	}
	book(picture(t, 30), picture(t, 40))
	if got := gray(ctx, t, e, person); got < 28 || got > 32 {
		t.Errorf("photo = %d", got)
	}
	first := photoIDs()
	if first["Alice"] == "" || first["Zoe"] == "" || first["Bad"] != "" {
		t.Errorf("contacts = %v", first)
	}
	// A contact without a chat has a photo too.
	if got := Must(e.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{first["Zoe"], missing}}))(t).Photos; len(got) != 1 {
		t.Errorf("photos = %v", got)
	}
	// An equal photo keeps its ID, and an old one goes away.
	book(picture(t, 30), picture(t, 45))
	if now := photoIDs(); now["Alice"] != first["Alice"] || now["Zoe"] == first["Zoe"] || blobs(t, e) != 2 {
		t.Errorf("contacts = %v, then %v, with %d pictures", first, now, blobs(t, e))
	}
	// The address book is more important than the network.
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 100))
	e.Eventually("two choices", func() bool { return len(choices(t, e, person).Choices) == 2 })
	if c := choices(t, e, person); c.Selected != "contacts" || !c.KeepUpToDate || c.Choices[1].Network != "whatsapp" {
		t.Errorf("choices = %v", c)
	}
	Must(e.DeleteContacts(ctx, &v1.DeleteContactsRequest{}))(t)
	wantGray(t, e, person, 100)
	if n := blobs(t, e); n != 1 {
		t.Errorf("%d pictures after the deletion of the contacts", n)
	}
}

// A device names its photos, and gives only the ones that Tutti does not have.
func TestPhotosComeAfterTheContacts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	book := func(versions ...string) []string {
		t.Helper()
		var in []*v1.ImportedContact
		for i, v := range versions {
			in = append(in, &v1.ImportedContact{Name: "Alice", Phones: []string{fmt.Sprintf("+3360000000%d", i+2)}, PhotoVersion: v})
		}
		return Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: in}))(t).MissingPhotos
	}
	give := func(version string, data []byte) {
		t.Helper()
		Must(e.ImportContactPhotos(ctx, &v1.ImportContactPhotosRequest{Photos: []*v1.ContactPhoto{{Version: version, Data: data}}}))(t)
	}
	if got := book("a", "b", "a", ""); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("missing photos = %v", got)
	}
	if got := gray(ctx, t, e, person); got != -1 {
		t.Errorf("photo before it came = %d", got)
	}
	give("a", picture(t, 30))
	give("b", []byte("text"))
	give("unknown", picture(t, 60))
	if got := gray(ctx, t, e, person); got < 28 || got > 32 || blobs(t, e) != 1 {
		t.Errorf("photo = %d, with %d pictures", got, blobs(t, e))
	}
	if got := book("a", "b"); !slices.Equal(got, []string{"b"}) {
		t.Errorf("missing photos of the second time = %v", got)
	}
	if got := gray(ctx, t, e, person); got < 28 || got > 32 {
		t.Errorf("photo after the second time = %d", got)
	}
	if book(""); blobs(t, e) != 0 {
		t.Errorf("%d pictures without a photo", blobs(t, e))
	}
}

func TestChoosePhoto(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 100))
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	wantGray(t, e, person, 100)
	set := func(r *v1.SetPhotoRequest) {
		t.Helper()
		r.PersonId = person
		Must(e.SetPhoto(ctx, r))(t)
	}

	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_Initials{Initials: true}})
	if got := gray(ctx, t, e, person); got != -1 {
		t.Errorf("photo with the initials = %d", got)
	}
	if c := choices(t, e, person); c.Selected != "" || c.KeepUpToDate || len(c.Choices) != 1 {
		t.Errorf("choices = %v", c)
	}
	network := choices(t, e, person).Choices[0].Id

	// The photo of a network stays, or it changes with the network.
	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: network}})
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 200))
	e.Eventually("the new photo is a choice", func() bool { return len(choices(t, e, person).Choices) == 2 })
	if c := choices(t, e, person); c.Selected != "own" || c.KeepUpToDate {
		t.Errorf("choices = %v", c)
	}
	wantGray(t, e, person, 100)
	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: "own"}, KeepUpToDate: true})
	wantGray(t, e, person, 100)
	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: network}, KeepUpToDate: true})
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 150))
	wantGray(t, e, person, 150)
	if n := blobs(t, e); n != 1 {
		t.Errorf("%d pictures", n)
	}

	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_Data{Data: picture(t, 10)}})
	wantGray(t, e, person, 10)
	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_Data{Data: picture(t, 20)}})
	wantGray(t, e, person, 20)
	if n := blobs(t, e); n != 2 {
		t.Errorf("%d pictures, one of them has no use", n)
	}

	changeSettings(t, e, func(s *v1.Settings) { s.InitialsOnly = true })
	if got := Must(e.ListPhotos(ctx, &v1.ListPhotosRequest{}))(t).Photos; len(got) != 0 {
		t.Errorf("photos with the option = %v", got)
	}
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 250))
	receive(t, e, alice("more"))
	changeSettings(t, e, func(s *v1.Settings) { s.InitialsOnly = false })
	wantGray(t, e, person, 20)
	set(&v1.SetPhotoRequest{Photo: &v1.SetPhotoRequest_ChoiceId{ChoiceId: network}, KeepUpToDate: true})
	wantGray(t, e, person, 250)
}

func TestPhotoOfAHiddenChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 100))
	receive(t, e, alice("secret"))
	person := personOf(t, e, "Alice")
	wantGray(t, e, person, 100)
	id := choices(t, e, person).Choices[0].PhotoId
	open := unlocked(t, e)
	Must(e.SetChatFlags(open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got := Must(e.ListPhotos(ctx, &v1.ListPhotosRequest{}))(t).Photos; len(got) != 0 {
		t.Errorf("photos = %v", got)
	}
	if got := Must(e.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{id}}))(t).Photos; len(got) != 0 {
		t.Error("the photo of a hidden chat is open")
	}
	if got := gray(open, t, e, person); got < 98 {
		t.Errorf("photo after the unlock = %d", got)
	}
}

// wantLocked makes sure that only these persons and teams have a photo without
// the unlock, and that the other photos are closed.
func wantLocked(t *testing.T, e *Env, open context.Context, want ...string) {
	t.Helper()
	ids := map[string]bool{}
	for _, p := range Must(e.ListPhotos(t.Context(), &v1.ListPhotosRequest{}))(t).Photos {
		ids[p.PhotoId] = true
		if id := p.GetPersonId() + p.GetTeamId(); !slices.Contains(want, id) {
			t.Errorf("the locked device gets the photo of %s", id)
		}
	}
	if len(ids) != len(want) {
		t.Errorf("%d photos, want %d", len(ids), len(want))
	}
	for _, p := range Must(e.ListPhotos(open, &v1.ListPhotosRequest{}))(t).Photos {
		got := Must(e.GetPhotos(t.Context(), &v1.GetPhotosRequest{PhotoIds: []string{p.PhotoId}}))(t).Photos
		if (len(got) == 1) != ids[p.PhotoId] {
			t.Errorf("%d pictures for %v", len(got), p)
		}
	}
}

func hideChat(t *testing.T, e *Env, open context.Context, r *v1.SetChatFlagsRequest) {
	t.Helper()
	r.Flags = &v1.ChatFlags{Hidden: true}
	Must(e.SetChatFlags(open, r))(t)
}

func TestPhotosOfAHiddenGroup(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	dan, eve, fay := &v1.FakeContact{Address: "@dan", Name: "Dan"}, &v1.FakeContact{Address: "@eve", Name: "Eve"}, &v1.FakeContact{Address: "@fay", Name: "Fay"}
	for i, c := range []*v1.FakeContact{dan, eve, fay} {
		setProfile(t, e, "telegram", c.Address, picture(t, uint8(50*i+50)))
	}
	group := func(title string, members ...*v1.FakeContact) string {
		t.Helper()
		id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: title, Members: members}))(t).GroupId
		receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: id, Body: "Sunday?"})
		return chatOf(t, e, title).GetTeamId()
	}
	climbing := group("Climbing", dan, eve, fay)
	group("Office", dan, fay)
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", Body: "hello"})
	people := map[string]string{}
	for _, m := range Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: climbing}))(t).Teams[0].Members {
		people[m.Name] = m.PersonId
	}
	wantGray(t, e, people["Dan"], 50)
	wantGray(t, e, people["Eve"], 100)
	wantGray(t, e, people["Fay"], 150)
	open := unlocked(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: climbing}})
	// Dan has a direct chat, and Fay has another group.
	wantLocked(t, e, open, people["Dan"], people["Fay"])
	if got := gray(open, t, e, people["Eve"]); got < 98 {
		t.Errorf("photo after the unlock = %d", got)
	}
}

func TestPhotoOfAMergedPerson(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	receive(t, e, carol("hello"))
	old, kept := personOf(t, e, "Alice"), personOf(t, e, "Carol")
	Must(e.SetPhoto(ctx, &v1.SetPhotoRequest{PersonId: old, Photo: &v1.SetPhotoRequest_Data{Data: picture(t, 10)}}))(t)
	id := choices(t, e, old).Choices[0].PhotoId
	merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: old}))(t).MergeId
	open := unlocked(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: kept}})
	wantLocked(t, e, open)
	if got := Must(e.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{id}}))(t).Photos; len(got) != 0 {
		t.Error("the photo of a merged person is open")
	}
	Must(e.UndoMerge(open, &v1.UndoMergeRequest{MergeId: merge}))(t)
	if got := gray(open, t, e, old); got < 8 || got > 12 {
		t.Errorf("photo after the undo = %d", got)
	}
}

func TestPhotoOfAHiddenContact(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("secret"))
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{
		{Name: "Alice", Phones: []string{"+33600000002"}, Emails: []string{"alice@home.example"}, Photo: picture(t, 30)},
		{Name: "Zoe", Phones: []string{"+33600000009"}, Photo: picture(t, 60)},
	}}))(t)
	// The contact of the user takes the place of the imported one, with its photo.
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: "Zoe", LastName: "Petit", Phones: []string{"+33600000009"}}}))(t)
	photos := map[string]string{}
	for _, c := range Must(e.ListContacts(ctx, &v1.ListContactsRequest{}))(t).Contacts {
		photos[c.FirstName+c.LastName] = c.PhotoId
	}
	if len(photos) != 2 || photos["Alice"] == "" || photos["ZoePetit"] == "" {
		t.Fatalf("contacts = %v", photos)
	}
	open := unlocked(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}})
	got := Must(e.GetPhotos(ctx, &v1.GetPhotosRequest{PhotoIds: []string{photos["Alice"], photos["ZoePetit"]}}))(t).Photos
	if len(got) != 1 || got[0].Id != photos["ZoePetit"] {
		t.Errorf("%d photos", len(got))
	}
}

func TestEachPhotoProblem(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 100))
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	wantGray(t, e, person, 100)
	n := uint8(100)
	next := func() []byte { n++; return picture(t, n) }
	EachFault(t, func() func(context.Context) error {
		if err := e.Nets["whatsapp"].SetPhoto("+33600000002", next()); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Pool.Exec(ctx, "UPDATE photo SET checked_at = 'epoch'"); err != nil {
			t.Fatal(err)
		}
		return e.Hub.FindPhotos
	})
	EachFault(t, func() func(context.Context) error {
		data := next()
		return run1(e.Hub.SetPhoto, &v1.SetPhotoRequest{PersonId: person, Photo: &v1.SetPhotoRequest_Data{Data: data}})
	})
	EachFault(t, func() func(context.Context) error {
		data := next()
		return run1(e.Hub.ImportContacts, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{{Name: "Alice", Phones: []string{"+33600000002"}, Photo: data}}})
	})
	EachFault(t, func() func(context.Context) error {
		version := fmt.Sprint(n)
		Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{Source: v1.ContactSource_CONTACT_SOURCE_PHONE, Contacts: []*v1.ImportedContact{{Name: "Alice", Phones: []string{"+33600000002"}, PhotoVersion: version}}}))(t)
		return run1(e.Hub.ImportContactPhotos, &v1.ImportContactPhotosRequest{Photos: []*v1.ContactPhoto{{Version: version, Data: next()}, {Version: "unknown", Data: next()}}})
	})
}

// A network tells that a group has a new picture, and the hub gets it without
// the wait of some days. A team that Tutti relays itself has no picture.
func TestPictureOfAGroupChanges(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Flat", Members: []*v1.FakeContact{{Address: "+33600000002", Name: "Alice"}, {Address: "+33600000003", Name: "Bob"}}}))(t).GroupId
	setProfile(t, e, "whatsapp", group, picture(t, 60))
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "Saturday?"})
	team := chatOf(t, e, "Flat").GetTeamId()
	wantGray(t, e, team, 60)
	if n := blobs(t, e); n != 1 {
		t.Errorf("%d pictures for one group", n)
	}

	setProfile(t, e, "whatsapp", group, picture(t, 120))
	wantGray(t, e, team, 120)
	e.Eventually("the old picture is gone", func() bool { return blobs(t, e) == 1 })
	// Without the word of the network, the hub looks some days later.
	if err := e.Nets["whatsapp"].SetPhoto(group, picture(t, 200)); err != nil {
		t.Fatal(err)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "Yes"})
	if err := e.Hub.FindPhotos(ctx); err != nil || gray(ctx, t, e, team) > 122 {
		t.Errorf("a picture that the network did not tell = %d, %v", gray(ctx, t, e, team), err)
	}
	e.Nets["whatsapp"].TellPhoto(group)
	wantGray(t, e, team, 200)
	setProfile(t, e, "whatsapp", group, nil)
	e.Eventually("the initials", func() bool { return gray(ctx, t, e, team) == -1 && blobs(t, e) == 0 })

	relay, alice, _ := relayTeam(t, e)
	setProfile(t, e, "whatsapp", "+33600000002", picture(t, 90))
	wantGray(t, e, alice, 90)
	if got := gray(ctx, t, e, relay.Id); got != -1 {
		t.Errorf("the photo of a team that Tutti relays = %d", got)
	}
}

// A large group does not take all the photos of a round: each chat gets its
// photo before the members of the groups.
func TestChatsGetTheirPhotoBeforeTheMembers(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.InitialsOnly = true })
	var many []*v1.FakeContact
	for i := range 30 {
		many = append(many, &v1.FakeContact{Address: fmt.Sprintf("+336100000%02d", i), Name: fmt.Sprint("Member ", i)})
	}
	small := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Climbing", Members: many[:2]}))(t).GroupId
	large := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Town", Members: many}))(t).GroupId
	if err := errors.Join(e.Nets["whatsapp"].SetPhoto("+33600000002", picture(t, 50)), e.Nets["whatsapp"].SetPhoto(small, picture(t, 100)), e.Nets["whatsapp"].SetPhoto(large, picture(t, 150))); err != nil {
		t.Fatal(err)
	}
	// The large group has the latest message.
	receive(t, e, alice("hello"))
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: many[0].Address, GroupId: small, Body: "Sunday?"})
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: many[5].Address, GroupId: large, Body: "News"})
	changeSettings(t, e, func(s *v1.Settings) { s.InitialsOnly = false })
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: many[5].Address, GroupId: large, Body: "More news"})
	wantGray(t, e, chatOf(t, e, "Town").GetTeamId(), 150)
	wantGray(t, e, chatOf(t, e, "Climbing").GetTeamId(), 100)
	wantGray(t, e, personOf(t, e, "Alice"), 50)
	var looked int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM photo").Scan(&looked); err != nil || looked >= 33 {
		t.Errorf("the hub looked at %d photos in one round, so this test shows nothing (%v)", looked, err)
	}
}
