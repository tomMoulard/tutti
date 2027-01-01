package hub_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func withFile(r *v1.ReceiveRequest, name, mediaType string, size int) *v1.ReceiveRequest {
	r.Files = []*v1.FakeFile{{Name: name, MediaType: mediaType, Data: make([]byte, size)}}
	return r
}

// keptFiles returns the names of the files that the hub has.
func keptFiles(t *testing.T, e *Env) (names string) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT coalesce(string_agg(name, ' ' ORDER BY id), '') FROM attachment WHERE blob_id IS NOT NULL").Scan(&names); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestFilesArriveByThemselves(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, withFile(alice("1"), "start.png", "image/png", 9))
	changeSettings(t, e, func(s *v1.Settings) {
		s.SaveFiles = v1.SaveFiles_SAVE_FILES_PHOTOS
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {SaveFiles: v1.SaveFiles_SAVE_FILES_ALL}}
	})
	receive(t, e, withFile(alice("2"), "plan.pdf", "application/pdf", 9))
	receive(t, e, withFile(alice("3"), "large.png", "image/png", 10<<20+1))
	if _, err := e.Nets["whatsapp"].ReceiveMessage(connector.Contact{Address: "+33600000002", Name: "Alice"}, "", connector.MessageReceived{
		Body: "4", At: time.Now().AddDate(0, 0, -3), Files: []connector.File{{Name: "old.png", MediaType: "image/png", Data: []byte("old")}},
	}); err != nil {
		t.Fatal(err)
	}
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{
		Target:  &v1.SetChatOptionsRequest_PersonId{PersonId: personOf(t, e, "Alice")},
		Options: &v1.ChatOptions{SaveFiles: v1.SaveFiles_SAVE_FILES_NEVER},
	}))(t)
	receive(t, e, withFile(alice("5"), "never.png", "image/png", 9))
	receive(t, e, withFile(&v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000009", FromName: "Zoe", Body: "6"}, "photo.png", "image/png", 9))
	receive(t, e, withFile(carol("7"), "notes.pdf", "application/pdf", 9))
	e.Eventually("the files that the user wants", func() bool { return keptFiles(t, e) == "photo.png notes.pdf" })

	// The job of a message that went away ends without a new try.
	if _, err := e.Pool.Exec(ctx, `INSERT INTO river_job (state, kind, args, max_attempts, priority, queue) VALUES ('available', 'file', '{"file_id": "gone"}', 5, 1, 'files')`); err != nil {
		t.Fatal(err)
	}
	e.Eventually("the end of all the jobs", func() bool {
		var n int
		err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'file' AND state <> 'completed'").Scan(&n)
		return err == nil && n == 0
	})
	if got := keptFiles(t, e); got != "photo.png notes.pdf" {
		t.Errorf("files = %s", got)
	}
}

// roll returns the photos for a phone of today, with a "+" for each one that goes to
// the phone.
func roll(ctx context.Context, t *testing.T, e *Env) (out string) {
	t.Helper()
	for _, p := range Must(e.ListCameraRoll(ctx, &v1.ListCameraRollRequest{LongMemory: true}))(t).Photos {
		if p.MediaType == "" || p.ReceivedAt == nil || p.AttachmentId == "" {
			t.Errorf("photo = %v", p)
		}
		out += fmt.Sprintf("%s%s ", p.Name, map[bool]string{true: "+"}[p.Save])
	}
	return out
}

func TestCameraRoll(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	yes, no := true, false
	want := func(ctx context.Context, what, want string) {
		t.Helper()
		if got := roll(ctx, t, e); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	on := func(on bool) { t.Helper(); changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll = on }) }
	on(true)
	receive(t, e, withFile(alice("1"), "a", "image/jpeg", 9))
	receive(t, e, withFile(alice("2"), "sticker", "image/webp", 9))
	receive(t, e, withFile(alice("3"), "file", "application/pdf", 9))
	for name, change := range map[string]string{
		"imported": "sent_at = now() - interval '5 days'", "old": "sent_at = now() - interval '8 days'", "gone": "deleted_at = now()",
	} {
		id, _ := receive(t, e, withFile(alice("4"), name, "image/jpeg", 9))
		if _, err := e.Pool.Exec(ctx, "UPDATE message SET "+change+" WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	receive(t, e, withFile(carol("6"), "c", "image/png", 9))
	receive(t, e, withFile(&v1.ReceiveRequest{Network: "email", FromAddress: "bob@example.com", FromName: "Bob", Body: "7"}, "logo", "image/png", 9))
	on(false)
	want(ctx, "off", "a c logo ")
	on(true)
	want(ctx, "everywhere", "a+ c+ logo ")
	changeSettings(t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {CameraRoll: &no}}
	})
	want(ctx, "not on Slack", "a+ c logo ")
	set := func(ctx context.Context, name string, on *bool) {
		t.Helper()
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{
			Target: &v1.SetChatOptionsRequest_PersonId{PersonId: personOf(t, e, name)}, Options: &v1.ChatOptions{CameraRoll: on},
		}))(t)
	}
	set(ctx, "Carol", &yes)
	set(ctx, "Alice", &no)
	want(ctx, "two chats with a choice", "a c+ logo ")

	// A hidden chat needs an open lock and its own option.
	person := personOf(t, e, "Carol")
	open := unlocked(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}})
	want(ctx, "locked", "a logo ")
	want(open, "unlocked, without the option", "a c logo ")
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.HiddenCameraRoll = true
	_, err := e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	want(ctx, "locked, with the option", "a logo ")
	want(open, "unlocked, with the option", "a c+ logo ")
}

// A photo can wait some days in Tutti before it goes to the phone. A shorter delay
// also gives the ones that wait.
func TestCameraRollWaits(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll, s.CameraRollAfterDays = true, 7 })
	for _, days := range []int{6, 8, 13, 36, 38} {
		id, _ := receive(t, e, withFile(carol(fmt.Sprint(days)), fmt.Sprint(days), "image/png", 9))
		for _, age := range []string{
			"UPDATE message SET sent_at = now() - make_interval(days => $2) WHERE id = $1",
			"UPDATE attachment SET created_at = now() - make_interval(days => $2) WHERE message_id = $1",
		} {
			if _, err := e.Pool.Exec(ctx, age, id, days); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, x := range []struct {
		delay int32
		want  string
	}{{7, "8+ 13+ 36+ "}, {30, "36+ "}, {0, "6+ 8+ 13+ 36+ "}} {
		changeSettings(t, e, func(s *v1.Settings) { s.CameraRollAfterDays = x.delay })
		if got := roll(ctx, t, e); got != x.want {
			t.Errorf("after %d days: %q, want %q", x.delay, got, x.want)
		}
	}
	// An older phone app forgets its photos after 8 days, and then saves them again.
	photos := Must(e.ListCameraRoll(ctx, &v1.ListCameraRollRequest{}))(t).Photos
	if len(photos) != 1 || photos[0].Name != "6" {
		t.Errorf("for an older app: %v", photos)
	}
}

// A network can remove a photo before the end of the delay, so the hub gets it
// when it arrives.
func TestPhotoThatWaitsForThePhoneArrivesAtOnce(t *testing.T) {
	t.Parallel()
	e := Start(t)
	no := false
	changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll = true })
	receive(t, e, withFile(alice("1"), "now.png", "image/png", 9))
	changeSettings(t, e, func(s *v1.Settings) {
		s.CameraRollAfterDays = 30
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {CameraRoll: &no}}
	})
	receive(t, e, withFile(carol("2"), "stays.png", "image/png", 9))
	receive(t, e, withFile(alice("3"), "plan.pdf", "application/pdf", 9))
	receive(t, e, withFile(alice("4"), "later.png", "image/png", 9))
	e.Eventually("the photo that waits", func() bool { return keptFiles(t, e) == "later.png" })
}

// An option is for the photos that arrive after it, also when the phone did not
// see the older ones.
func TestCameraRollLeavesOlderPhotos(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	want := func(ctx context.Context, what, want string) {
		t.Helper()
		if got := roll(ctx, t, e); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	receive(t, e, withFile(carol("1"), "before", "image/png", 9))
	changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll = true })
	receive(t, e, withFile(carol("2"), "after", "image/png", 9))
	want(ctx, "on", "before after+ ")

	open := unlocked(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Carol")}})
	receive(t, e, withFile(carol("3"), "secret", "image/png", 9))
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.HiddenCameraRoll = true
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	receive(t, e, withFile(carol("4"), "chosen", "image/png", 9))
	want(open, "hidden", "before after+ secret chosen+ ")
}

// Nothing gets a file that opens one time before the user opens it.
func TestFileForOneTimeDoesNotArriveByItself(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.SaveFiles, s.CameraRoll = v1.SaveFiles_SAVE_FILES_ALL, true })
	receive(t, e, oncePicture("the secret picture"))
	if got := roll(ctx, t, e); got != "" {
		t.Errorf("the photos for the phone = %q", got)
	}
	var jobs int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'file'").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 {
		t.Errorf("%d downloads", jobs)
	}
}

// The files of a chat have the same choices after a merge, its undo, and a split.
func TestMergeAndSplitKeepTheChoicesOfTheFiles(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	const never, photos, all = v1.SaveFiles_SAVE_FILES_NEVER, v1.SaveFiles_SAVE_FILES_PHOTOS, v1.SaveFiles_SAVE_FILES_ALL
	files := func(save v1.SaveFiles, roll *bool) *v1.ChatOptions {
		return &v1.ChatOptions{SaveFiles: save, CameraRoll: roll}
	}
	for name, x := range map[string]struct{ kept, moved, want *v1.ChatOptions }{
		"only the moved chat has a choice": {files(0, nil), files(photos, &yes), files(photos, &yes)},
		"only the kept chat has a choice":  {files(all, &yes), files(0, nil), files(all, &yes)},
		"a chat keeps its photos in Tutti": {files(all, &yes), files(never, &no), files(all, &no)},
		"the kept chat refuses":            {files(never, &no), files(photos, &yes), files(photos, &no)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, ctx := Start(t), t.Context()
			kept := e.Receive("whatsapp", "+33600000001", "Sam", "one")
			moved := e.Receive("slack", "U0SAM", "Sam at work", "two")
			set := func(person string, o *v1.ChatOptions) {
				Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o}))(t)
			}
			same := func(when, person string, want *v1.ChatOptions) {
				t.Helper()
				if got := Must(e.Hub.ChatOptions(ctx, person))(t); !proto.Equal(got, want) {
					t.Errorf("%s: %v, want %v", when, got, want)
				}
			}
			set(kept, x.kept)
			set(moved, x.moved)
			merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
			same("after the merge", kept, x.want)
			Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merge}))(t)
			same("the kept chat after the undo", kept, x.want)
			same("the moved chat after the undo", moved, x.want)

			Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t)
			set(kept, files(never, &no))
			split := Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: kept, IdentityId: identity(t, e, kept, "slack")}))(t).PersonId
			same("after the split", split, files(never, &no))
		})
	}
}

// A new group with the same people is the same chat, also for its first photo.
func TestCameraRollOfANewGroupOfAChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := unlocked(t, e)
	changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll = true })
	carol, erin := connector.Contact{Address: "U0CAROL", Name: "Carol"}, connector.Contact{Address: "U0ERIN", Name: "Erin"}
	photo := func(group, name string) string {
		t.Helper()
		in := connector.Conversation{ID: "group:" + group, Title: group, Members: []connector.Contact{carol, erin}}
		file := connector.File{Name: name, MediaType: "image/png", Data: []byte("photo")}
		if err := e.Hub.Ingest(ctx, "slack", connector.MessageReceived{Conversation: in, Sender: &carol, ExternalID: name, Body: name, At: time.Now(), Files: []connector.File{file}}); err != nil {
			t.Fatal(err)
		}
		var team string
		if err := e.Pool.QueryRow(ctx, "SELECT team_id FROM message WHERE body = $1", name).Scan(&team); err != nil {
			t.Fatal(err)
		}
		return team
	}
	first := photo("One", "a")
	no := false
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: first}, Options: &v1.ChatOptions{CameraRoll: &no}}))(t)
	if second := photo("Two", "b"); second == first {
		t.Fatal("the two groups are one team")
	}
	if got := roll(ctx, t, e); got != "a b " {
		t.Errorf("the photos = %q", got)
	}
	var marked int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM attachment WHERE name = 'b' AND camera_roll").Scan(&marked); err != nil {
		t.Fatal(err)
	}
	if marked != 0 {
		t.Error("the first photo of the new group is for the phone")
	}
}

// New groups can arrive while the hub stores the file of a person.
func TestFileArrivesTogetherWithNewGroups(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	var g errgroup.Group
	for _, network := range []string{"slack", "email"} {
		sender := connector.Contact{Address: "carol@example.com", Name: "Carol"}
		send := func(i int, in connector.Conversation, files ...connector.File) error {
			id := fmt.Sprintf("%s %s %d", network, in.ID, i)
			return e.Hub.Ingest(ctx, network, connector.MessageReceived{Conversation: in, Sender: &sender, ExternalID: id, Body: id, At: time.Now(), Files: files})
		}
		// The groups and the files come from a person that the hub knows.
		if err := send(-1, connector.Conversation{ID: "direct", Peer: &sender}); err != nil {
			t.Fatal(err)
		}
		g.Go(func() error {
			for i := range 100 {
				group := connector.Conversation{ID: fmt.Sprintf("group:%d", i), Title: "Group", Members: []connector.Contact{sender}}
				if err := send(i, group); err != nil {
					return err
				}
			}
			return nil
		})
		g.Go(func() error {
			for i := range 100 {
				if err := send(i, connector.Conversation{ID: "direct", Peer: &sender}, connector.File{Name: "a.png", MediaType: "image/png", Data: []byte("a")}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
}
