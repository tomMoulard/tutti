package hub_test

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestFonts(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	add := func(name string) error {
		_, err := e.AddFont(ctx, &v1.AddFontRequest{Name: name, Data: []byte("OTTO of the user")})
		return err
	}
	if err := add("My hand"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, add("My hand"), connect.CodeAlreadyExists)
	wantCode(t, add("Lora"), connect.CodeAlreadyExists)

	fonts := Must(e.ListFonts(ctx, &v1.ListFontsRequest{}))(t).Fonts
	if f := fonts[0]; f.Name != "My hand" || f.Kind != v1.FontKind_FONT_KIND_OWN {
		t.Errorf("the first font = %v", f)
	}
	if !slices.ContainsFunc(fonts, func(f *v1.Font) bool { return f.Name == "Caveat" && f.Kind == v1.FontKind_FONT_KIND_HAND }) {
		t.Error("Google Fonts is not in the list")
	}
	for path, want := range map[string]struct{ status, bytes int }{
		"regular/My%20hand": {http.StatusOK, 16},
		"sample/My%20hand":  {http.StatusOK, 16},
		"bold/My%20hand":    {http.StatusNoContent, 0},
		"regular/Caveat":    {http.StatusOK, 75528},
		"bold/Pacifico":     {http.StatusNoContent, 0},
		"regular/Nobody":    {http.StatusNotFound, 30},
		"italic/Caveat":     {http.StatusNotFound, 30},
	} {
		req := Must(http.NewRequestWithContext(ctx, http.MethodGet, e.URL+"/fonts/"+path, nil))(t)
		res, err := e.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body := Must(io.ReadAll(res.Body))(t)
		_ = res.Body.Close()
		if res.StatusCode != want.status || len(body) != want.bytes {
			t.Errorf("%s = %d with %d bytes", path, res.StatusCode, len(body))
		}
	}
	Must(e.DeleteFont(ctx, &v1.DeleteFontRequest{Name: "My hand"}))(t)
	for i := range 20 {
		if err := add(fmt.Sprint("Font ", i)); err != nil {
			t.Fatal(err)
		}
	}
	wantCode(t, add("One more"), connect.CodeInvalidArgument)
}

func TestDeviceGetsTheNewFileOfAFont(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	add := func(data string) {
		Must(e.AddFont(ctx, &v1.AddFontRequest{Name: "My hand", Data: []byte(data)}))(t)
	}
	get := func(tag string) (int, string) {
		req := Must(http.NewRequestWithContext(ctx, http.MethodGet, e.URL+"/fonts/regular/My%20hand", nil))(t)
		req.Header.Set("If-None-Match", tag)
		res, err := e.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if c := res.Header.Get("Cache-Control"); c != "private, no-cache" {
			t.Errorf("Cache-Control = %q", c)
		}
		return res.StatusCode, res.Header.Get("ETag")
	}
	add("OTTO wrong")
	_, wrong := get("")
	if status, _ := get(wrong); status != http.StatusNotModified {
		t.Errorf("the same file again = %d", status)
	}
	Must(e.DeleteFont(ctx, &v1.DeleteFontRequest{Name: "My hand"}))(t)
	add("OTTO right")
	if status, _ := get(wrong); status != http.StatusOK {
		t.Errorf("a new file with the same name = %d", status)
	}
}

func TestTheUpdateKeepsTheFont(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("sms", "+33600000002", "Bob", "hi")
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{TextPx: 18}}))(t)
	for old, want := range map[string]struct{ app, chat string }{
		"FONT_GEIST":    {"", "Geist"},
		"FONT_SYSTEM":   {"Font of the device", "Font of the device"},
		"FONT_SERIF":    {"Lora", "Lora"},
		"FONT_ROUND":    {"Nunito", "Nunito"},
		"FONT_MONO":     {"JetBrains Mono", "JetBrains Mono"},
		"FONT_READABLE": {"Atkinson Hyperlegible Next", "Atkinson Hyperlegible Next"},
	} {
		for _, table := range []string{"settings", "chat_flags"} {
			if _, err := e.Pool.Exec(ctx, "UPDATE "+table+" SET options = options || jsonb_build_object('font', $1::text)", old); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.Pool.Exec(ctx, "DROP TABLE font"); err != nil {
			t.Fatal(err)
		}
		migrateAgain(t, e, "fonts")
		s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
		if s.Font != want.app || s.MessageFont != want.app || s.EmailFont != want.app || s.CodeFont != "" {
			t.Errorf("%s: the settings have %q, %q, %q, %q", old, s.Font, s.MessageFont, s.EmailFont, s.CodeFont)
		}
		if o := chatOf(t, e, "Bob").Options; o.Font != want.chat || o.TextPx != 18 {
			t.Errorf("%s: the chat has %v", old, o)
		}
	}
}
