package hub_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"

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

// roll returns the photos of the last days, with a "+" for each one that goes to
// the phone.
func roll(ctx context.Context, t *testing.T, e *Env) (out string) {
	t.Helper()
	for _, p := range Must(e.ListCameraRoll(ctx, &v1.ListCameraRollRequest{}))(t).Photos {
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
