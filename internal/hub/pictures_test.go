package hub_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// sticker is a square of this color with nothing around it.
func sticker(t *testing.T, c color.Color) string {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 30, 30))
	draw.Draw(m, image.Rect(5, 5, 25, 25), image.NewUniform(c), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestClearBackgroundOfAReceivedPicture(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	in := alice("")
	in.Files = []*v1.FakeFile{
		{Name: "a.png", MediaType: "image/png", Data: []byte(sticker(t, color.NRGBA{200, 20, 20, 255}))},
		{Name: "b.png", MediaType: "image/png", Data: []byte("damaged")},
		{Name: "c.txt", MediaType: "text/plain", Data: []byte("text")},
	}
	id, _ := receive(t, e, in)
	person := personOf(t, e, "Alice")
	files := last(t, e, person).Attachments
	if files[0].Clear != v1.Clear_CLEAR_UNSPECIFIED {
		t.Error("Tutti looked at a picture that it does not have")
	}
	for _, f := range files {
		download(t, e, f.Id, "")
	}
	files = last(t, e, person).Attachments
	if files[0].Clear != v1.Clear_CLEAR_COLORED || files[1].Clear != v1.Clear_CLEAR_UNSPECIFIED {
		t.Errorf("clear = %v", files)
	}
	var looked int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM attachment WHERE clear IS NOT NULL").Scan(&looked); err != nil || looked != 2 {
		t.Errorf("Tutti looked at %d files, %v", looked, err)
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET clear = 'light' WHERE id = $1", files[0].Id); err != nil {
		t.Fatal(err)
	}
	download(t, e, files[0].Id, "")
	bob := e.Receive("telegram", "2002", "Bob", "b")
	Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: bob, Network: "telegram"}}}))(t)
	if f := last(t, e, bob).Attachments[0]; f.Clear != v1.Clear_CLEAR_LIGHT {
		t.Errorf("the copy, or a second look = %v", f)
	}
}

func TestClearBackgroundOfAnUpload(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("telegram", "2002", "Bob", "b")
	dark, _ := upload(t, e, "dark.png", sticker(t, color.Black))
	light, _ := upload(t, e, "light.png", sticker(t, color.White))
	Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: "telegram", AttachmentIds: []string{dark, light}}))(t)
	files := last(t, e, person).Attachments
	if files[0].Clear != v1.Clear_CLEAR_DARK || files[1].Clear != v1.Clear_CLEAR_LIGHT {
		t.Errorf("clear = %v", files)
	}
}

func TestUploadTellsTheComposerOfItsClearBackground(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	send := func(name, content string) (out struct {
		ID    string
		Clear v1.Clear
	},
	) {
		r, err := e.HTTP.Post(e.URL+"/files?name="+name, "application/octet-stream", strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := send("dark.png", sticker(t, color.Black)); got.Clear != v1.Clear_CLEAR_DARK {
		t.Errorf("a dark picture = %v", got)
	}
	// A film takes long, so Tutti looks at its first download.
	film := send("film.webm", "a film")
	looked := func() (yes bool) {
		if err := e.Pool.QueryRow(ctx, "SELECT clear IS NOT NULL FROM attachment WHERE id = $1", film.ID).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	if film.Clear != v1.Clear_CLEAR_UNSPECIFIED || looked() {
		t.Error("the upload waited for a look at the film")
	}
	download(t, e, film.ID, "")
	if !looked() {
		t.Error("nothing looked at the film")
	}
}

func TestOnlyTelegramFillsAClearBackground(t *testing.T) {
	t.Parallel()
	for _, n := range Must(Start(t).ListNetworks(t.Context(), &v1.ListNetworksRequest{}))(t).Networks {
		if n.FillsClear != (n.Id == "telegram") {
			t.Errorf("%s: %t", n.Id, n.FillsClear)
		}
	}
}

func TestMessageHasThePersonOfItsSender(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("whatsapp", "+33600000002", "Alice", "Hello")
	Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Hi"}))(t)
	messages := chat(t, e, person).Messages
	if messages[0].SenderPersonId != person || messages[1].SenderPersonId != "" {
		t.Errorf("senders = %q, %q", messages[0].SenderPersonId, messages[1].SenderPersonId)
	}
}
