package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, start(t).connector(), alice)
}

var copied = `curl 'https://discord.com/api/v9/channels/300/messages?limit=50' -H 'User-Agent: Firefox' -H 'Authorization: token' -H 'X-Super-Properties: ` +
	base64.StdEncoding.EncodeToString([]byte(program)) + `' -H 'Cookie: a=b'`

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	log := func(request string) (connector.Step, error) {
		p, err := driver{s.web()}.Start(t.Context(), map[string]string{"request": request})
		if err != nil {
			return connector.Step{}, err
		}
		defer p.Close()
		return p.Next(t.Context(), connector.Step{})
	}
	for request, want := range map[string]string{
		"token": "Copy as cURL",
		strings.Replace(copied, "discord.com", "example.com", 1):        "Copy as cURL",
		strings.Replace(copied, "Authorization", "X-Other", 1):          "this request has no session",
		strings.Replace(copied, "X-Super-Properties: ", "X-Other: ", 1): "does not describe the browser",
	} {
		if _, err := log(request); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", request, err)
		}
	}
	step, err := log(copied)
	if err != nil || step.Address != "ada" {
		t.Fatalf("login = %+v, %v", step, err)
	}
	var l login
	if err := json.Unmarshal(step.Login, &l); err != nil || l.Me != me || l.session != browser() {
		t.Errorf("login = %+v, %v", l, err)
	}
	s.refuse("GET /users/@me", http.StatusUnauthorized, "")
	if _, err := log(copied); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("an ended session = %v", err)
	}
	for _, text := range []string{"{", "{}"} {
		if _, err := (driver{}).Open(json.RawMessage(text), nil); err == nil {
			t.Errorf("%s opens", text)
		}
	}
}

func TestANewTokenIsStored(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.ready["auth_token"] = "new"
	data, _ := json.Marshal(login{browser(), me})
	saved := make(chan login, 1)
	c, err := driver{s.web()}.Open(data, func(text json.RawMessage) error {
		var l login
		err := json.Unmarshal(text, &l)
		saved <- l
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s.run(t, c.(*discord))
	if l := next(t, saved); l.Me != me || l.Token != "new" {
		t.Errorf("saved = %+v", l)
	}
}

func TestTheStartReadsTheNewMessages(t *testing.T) {
	t.Parallel()
	s := start(t)
	old := s.write(direct, alice, "Old", fields{"id": idAt(time.Now().Add(-90 * 24 * time.Hour))})
	first := s.write(direct, alice, "First", nil)
	last := s.write(direct, alice, "Hello", fields{"reactions": []fields{{"emoji": fields{"name": "👍"}, "count": 2, "me": true}}})
	s.write(general, bob, "Who climbs?", nil)
	climbs := s.write(general, me, "I do", nil)
	s.write(rules, bob, "Nothing for you", nil)
	named := s.write(rules, bob, "Read this, <@1>", fields{"mentions": []fields{person(me, "ada", "Ada")}})
	private := s.ready["private_channels"].([]fields)
	channels := s.ready["guilds"].([]fields)[0]["channels"].([]fields)
	lastID(private[0], last["id"])
	lastID(private[1], old["id"])
	lastID(channels[0], climbs["id"])
	lastID(channels[1], named["id"])
	s.ready["private_channels"] = append(private, fields{"id": "302", "type": 1, "is_spam": true, "last_message_id": named["id"]})
	s.ready["read_state"] = fields{"entries": []fields{{"id": direct, "last_message_id": first["id"]}, {"id": rules, "last_message_id": 0, "mention_count": 1}}}

	events, _ := s.run(t, s.connector())
	m := nextOf[connector.MessageReceived](t, events)
	if m.Body != "Read this, @Ada" || !m.Mentioned || !m.Mentions[0].Owner || m.Conversation.Title != "#rules, Climbers" || m.Sender.Name != "bob" {
		t.Errorf("mention = %+v", m)
	}
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Who climbs?" || m.Mentioned || m.Conversation.Title != "#general, Climbers" {
		t.Errorf("message of a channel = %+v", m)
	}
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "I do" || m.Sender != nil {
		t.Errorf("own message = %+v", m)
	}
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "First" || !m.Seen || m.Conversation.Peer.Name != "Alice Martin" {
		t.Errorf("read message = %+v", m)
	}
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Hello" || m.Seen {
		t.Errorf("new message = %+v", m)
	}
	if r := nextOf[connector.ReactionChanged](t, events); r.From != nil || r.Emoji != "👍" {
		t.Errorf("own reaction = %+v", r)
	}
	if r := nextOf[connector.ReactionChanged](t, events); r.From == nil || r.From.Address != alice {
		t.Errorf("reaction of the other person = %+v", r)
	}
	if got := s.called("GET /channels/" + group); len(got) > 0 {
		t.Errorf("Tutti reads an old chat: %v", got)
	}
}

func TestAChatWithoutAccessDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	s := start(t)
	m := s.write(direct, alice, "Hello", nil)
	private := s.ready["private_channels"].([]fields)
	lastID(private[0], m["id"])
	lastID(private[1], s.write(group, bob, "Trip", nil)["id"])
	s.refuse("GET /channels/301/messages", http.StatusForbidden, `{"code":50001}`)
	events, _ := s.run(t, s.connector())
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Hello" {
		t.Errorf("message = %+v", m)
	}

	s.refuse("GET /channels/301/messages", http.StatusInternalServerError, "")
	events, _ = s.run(t, s.connector())
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Hello" {
		t.Errorf("message after a problem of the server = %+v", m)
	}
}

func TestTheStartWaitsAsLongAsDiscordAsks(t *testing.T) {
	t.Parallel()
	s := start(t)
	lastID(s.ready["private_channels"].([]fields)[0], s.write(direct, alice, "Hello", nil)["id"])
	s.refuse("GET /channels/300/messages", http.StatusTooManyRequests, `{"retry_after":0.02}`)
	d := s.connector()
	d.patience = time.Millisecond
	events, _ := s.run(t, d)
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Hello" {
		t.Errorf("message = %+v", m)
	}
	if got := s.called("GET /gateway"); len(got) != 1 {
		t.Errorf("Tutti logged in %d times", len(got))
	}
}

func TestTheStartContinuesAfterALostConnection(t *testing.T) {
	t.Parallel()
	s := start(t)
	private := s.ready["private_channels"].([]fields)
	lastID(private[0], s.write(direct, alice, "Second", nil)["id"])
	lastID(private[1], s.write(group, bob, "First", nil)["id"])
	s.refuse("GET /channels/300/messages", -1, "")
	s.refuse("GET /channels/300/messages", -1, "") // The program for HTTP tries one time more.
	events, _ := s.run(t, s.connector())
	for _, want := range []string{"First", "Second"} {
		if m := nextOf[connector.MessageReceived](t, events); m.Body != want {
			t.Errorf("message = %+v, want %s", m, want)
		}
	}
	if got := s.starts(); len(got) != 2 || got[1]["op"] != float64(opIdentify) {
		t.Errorf("the connections start with %+v", got)
	}
}

func TestALongStartKeepsTheConnection(t *testing.T) {
	t.Parallel()
	s := start(t)
	events, _ := s.run(t, s.connector())
	const all = 2 * maxPackets
	go func() {
		for range all {
			s.tell("TYPING_START", fields{"channel_id": direct, "user_id": alice})
		}
	}()
	time.Sleep(300 * time.Millisecond) // The hub takes nothing for many signs of life.
	for range all {
		nextOf[connector.Typing](t, events)
	}
	if got := s.called("GET /gateway"); len(got) != 1 || len(s.starts()) != 1 {
		t.Errorf("the connection started %d times", len(s.starts()))
	}
}

func TestANewPersonHasAName(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	events, _ := s.run(t, d)
	s.tell("MESSAGE_REACTION_ADD", fields{
		"channel_id": general, "guild_id": climb, "message_id": "7", "user_id": "22", "emoji": fields{"name": "👍"},
		"member": fields{"user": person("22", "carol", "Carol")},
	})
	if e := nextOf[connector.ReactionChanged](t, events); e.From.Name != "Carol" {
		t.Errorf("reaction = %+v", e.From)
	}
	s.tell("RELATIONSHIP_ADD", fields{"id": "23", "type": 2, "user": person("23", "dan", "Dan")})
	nextOf[connector.BlocksChanged](t, events)
	if all, _ := d.Blocked(t.Context()); len(all) != 1 || all[0].Name != "Dan" {
		t.Errorf("blocked = %+v", all)
	}
}

func TestTheEvents(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	events, _ := s.run(t, d)

	s.tell("MESSAGE_CREATE", s.write(direct, alice, "", fields{"type": 3}))
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "[Call]" || m.Sender.Address != alice {
		t.Errorf("call = %+v", m)
	}
	s.tell("MESSAGE_CREATE", s.write(group, alice, "New name", fields{"type": 4}))
	s.tell("MESSAGE_CREATE", s.write(rules, alice, "Not for the owner", nil))
	s.tell("MESSAGE_CREATE", "broken")
	s.tell("MESSAGE_UPDATE", fields{"id": "9", "channel_id": direct, "content": "with a preview"})
	s.tell("MESSAGE_DELETE", "broken")
	s.tell("RELATIONSHIP_ADD", "broken")
	s.tell("CHANNEL_UPDATE", "broken")
	s.tell("CHANNEL_RECIPIENT_ADD", "broken")
	s.tell("TYPING_START", fields{"channel_id": general, "guild_id": climb, "user_id": bob})
	s.tell("TYPING_START", fields{"channel_id": direct, "user_id": me})
	s.tell("TYPING_START", fields{"channel_id": direct, "user_id": alice})
	if e := nextOf[connector.Typing](t, events); e.ConversationID != direct || e.From.Name != "Alice Martin" {
		t.Errorf("typing = %+v", e)
	}
	s.tell("MESSAGE_CREATE", s.write("404", bob, "Guides, look", fields{"mention_roles": []string{"500"}}))
	if m := nextOf[connector.MessageReceived](t, events); !m.Mentioned || m.Conversation.Title != "New thread, #general, Climbers" {
		t.Errorf("message of a new thread = %+v", m)
	}
	s.tell("CHANNEL_RECIPIENT_ADD", fields{"channel_id": "320", "user": person("22", "carol", "Carol")})
	s.tell("MESSAGE_CREATE", s.write("320", alice, "Hello", nil))
	if m := nextOf[connector.MessageReceived](t, events); m.Conversation.ID != "320" || m.Conversation.Peer == nil || m.Conversation.Peer.Name != "Carol" {
		t.Errorf("message of a new chat = %+v", m)
	}
	s.refuse("GET /channels/405", http.StatusNotFound, "")
	s.tell("MESSAGE_CREATE", s.write("405", bob, "Gone", nil))
	s.tell("MESSAGE_ACK", fields{"channel_id": direct, "message_id": idAt(time.Now())})
	if e := nextOf[connector.MessagesRead](t, events); !e.ByOwner || e.ConversationID != direct || time.Since(e.SentAt) > time.Minute {
		t.Errorf("read = %+v", e)
	}
	s.tell("MESSAGE_REACTION_REMOVE", fields{"channel_id": direct, "message_id": "7", "user_id": alice, "emoji": fields{"id": "8", "name": "rope"}})
	if e := nextOf[connector.ReactionChanged](t, events); !e.Removed || e.Emoji != ":rope:" || e.From.Address != alice {
		t.Errorf("reaction = %+v", e)
	}
	s.tell("MESSAGE_DELETE_BULK", fields{"channel_id": group, "ids": []string{"7", "8"}})
	for _, id := range []string{"7", "8"} {
		if e := nextOf[connector.MessageDeleted](t, events); e.ExternalID != id {
			t.Errorf("deletion = %+v", e)
		}
	}

	s.tell("CHANNEL_UPDATE", fields{"id": group, "type": 3, "name": "Summit", "icon": "new"})
	if e := nextOf[connector.PhotoChanged](t, events); e.ConversationID != group {
		t.Errorf("photo = %+v", e)
	}
	s.tell("CHANNEL_RECIPIENT_REMOVE", fields{"channel_id": group, "user": person(bob, "bob", "")})
	s.tell("CHANNEL_RECIPIENT_ADD", fields{"channel_id": group, "user": person("22", "carol", "Carol")})
	s.tell("MESSAGE_CREATE", s.write(group, alice, "Welcome", nil))
	m := nextOf[connector.MessageReceived](t, events)
	if len(m.Conversation.Members) != 2 || m.Conversation.Members[1].Name != "Carol" || m.Conversation.Title != "Summit" {
		t.Errorf("group = %+v", m.Conversation)
	}

	s.tell("RELATIONSHIP_ADD", fields{"id": bob, "type": 2})
	nextOf[connector.BlocksChanged](t, events)
	if all, _ := d.Blocked(t.Context()); len(all) != 1 || all[0].Name != "bob" {
		t.Errorf("blocked = %+v", all)
	}
	s.tell("RELATIONSHIP_REMOVE", fields{"id": bob, "type": 2})
	nextOf[connector.BlocksChanged](t, events)
	if all, _ := d.Blocked(t.Context()); len(all) != 0 {
		t.Errorf("blocked = %+v", all)
	}

	s.tell("GUILD_UPDATE", fields{"id": climb, "name": "Alpinists"})
	s.tell("USER_GUILD_SETTINGS_UPDATE", fields{"guild_id": climb, "message_notifications": 0})
	s.tell("MESSAGE_CREATE", s.write(rules, bob, "For all", nil))
	if m := nextOf[connector.MessageReceived](t, events); m.Conversation.Title != "#rules, Alpinists" || m.Mentioned {
		t.Errorf("after the change of the server = %+v", m)
	}
}

func TestAConnectionContinues(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	events, end := s.run(t, d)
	s.tell("MESSAGE_CREATE", s.write(direct, alice, "One", nil))
	nextOf[connector.MessageReceived](t, events)
	s.packets <- fields{"op": opHeartbeat}
	s.packets <- fields{"op": opReconnect}
	s.tell("MESSAGE_CREATE", s.write(direct, alice, "Two", nil))
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Two" {
		t.Errorf("after a new connection = %+v", m)
	}
	resume, _ := s.starts()[1]["d"].(map[string]any)
	if s.starts()[1]["op"] != float64(opResume) || resume["session_id"] != "session" || resume["seq"] != float64(2) {
		t.Errorf("the second connection starts with %+v", s.starts()[1])
	}
	identify, _ := s.starts()[0]["d"].(map[string]any)
	if state, _ := identify["presence"].(map[string]any); state["status"] != "invisible" || state["afk"] != true {
		t.Errorf("the first connection starts with %+v", s.starts()[0])
	}
	for len(s.called("beat")) == 0 {
		time.Sleep(time.Millisecond)
	}
	s.packets <- websocket.StatusCode(1001)
	s.tell("MESSAGE_CREATE", s.write(direct, alice, "Three", nil))
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Three" || s.starts()[2]["op"] != float64(opResume) {
		t.Errorf("after the end of the connection = %+v, %v", m, s.starts()[2])
	}

	four := s.write(direct, alice, "Four", nil)
	lastID(s.ready["private_channels"].([]fields)[0], four["id"])
	s.packets <- fields{"op": opInvalid, "d": false}
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "Four" || s.starts()[3]["op"] != float64(opIdentify) {
		t.Errorf("after the end of the session = %+v, %v", m, s.starts()[3])
	}
	s.packets <- websocket.StatusCode(4004)
	if err := next(t, end); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong token = %v", err)
	}
}

func TestTheHubLearnsThatDiscordDoesNotAnswer(t *testing.T) {
	t.Parallel()
	s := start(t)
	_, end := s.run(t, s.connector())
	for range maxTries {
		s.refuse("GET /", http.StatusServiceUnavailable, "")
	}
	s.packets <- websocket.StatusCode(1001)
	if err := next(t, end); err == nil {
		t.Error("no connection has no error")
	}
	if got := s.starts(); len(got) != 1 {
		t.Errorf("the connection started %d times", len(got))
	}
}

func TestASilentConnectionEnds(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.hello = `{"op":10,"d":{"heartbeat_interval":1}}`
	l, err := newClient(browser(), s.web()).dial(t.Context(), &place{})
	if err != nil {
		t.Fatal(err)
	}
	l.live(t.Context()) // It heard nothing, so it ends.
	packets, end := l.packets(t.Context())
	for range packets { //nolint:revive // Only the end is important.
	}
	if end() == nil {
		t.Error("the connection is open")
	}
}

func TestTheConnectionIsRefused(t *testing.T) {
	t.Parallel()
	run := func(s *server) error {
		return s.connector().Run(t.Context(), func(context.Context, connector.Event) error { return nil })
	}
	for name, prepare := range map[string]func(*server){
		"no address":        func(s *server) { s.refuse("GET /gateway", 500, "") },
		"a strange address": func(s *server) { s.refuse("GET /gateway", 200, `{"url":"wss://example.com"}`) },
		"no connection":     func(s *server) { s.refuse("GET /", 500, "") },
		"a strange hello":   func(s *server) { s.hello = `{"op":1}` },
		"no hello":          func(s *server) { s.hello = "?" },
		"a strange start":   func(s *server) { s.ready["guilds"] = "none" },
	} {
		s := start(t)
		prepare(s)
		if err := run(s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReadText(t *testing.T) {
	t.Parallel()
	d := newDirectory(me)
	d.keepGuild(guild{ID: climb, Channels: []channel{{ID: general, Name: "general"}}, Roles: []named{{"500", "guides"}}})
	at := func(start, length int, m connector.Mention) connector.Mention {
		m.Part = core.Part{Start: start, Length: length}
		return m
	}
	for name, x := range map[string]struct {
		m        string
		want     string
		mentions []connector.Mention
	}{
		"people": {
			`{"content":"🎉 <@21> and <@!1>, @everyone","mention_everyone":true,"mentions":[{"id":"21","username":"bob"},{"id":"1","username":"ada"}]}`,
			"🎉 @bob and @ada, @everyone",
			[]connector.Mention{at(3, 4, connector.Mention{Address: bob}), at(12, 4, connector.Mention{Address: me, Owner: true}), at(18, 9, connector.Mention{Everyone: true})},
		},
		"only a text":    {`{"content":"@everyone <3"}`, "@everyone <3", nil},
		"places":         {`{"content":"<@&500> in <#401>, <@&9> in <#9>"}`, "@guides in #general, @role in #channel", nil},
		"emoji and time": {`{"content":"<:rope:1><a:apple:2> <t:1767225600:R>"}`, ":rope::apple: 2026-01-01 00:00 UTC", nil},
		"a preview":      {`{"content":"https://a.example","embeds":[{"title":"A"}]}`, "https://a.example", nil},
		"a card":         {`{"embeds":[{"title":"A","description":"B","url":"https://a.example"}]}`, "A\nB\nhttps://a.example", nil},
		"parts":          {`{"sticker_items":[{"name":"Hi"}],"poll":{"question":{"text":"When?"}}}`, "[Sticker: Hi]\n[Poll: When?]", nil},
		"a file":         {`{"attachments":[{"filename":"a"}]}`, "", nil},
		"nothing":        {`{}`, onlyThere, nil},
	} {
		var m message
		if err := json.Unmarshal([]byte(x.m), &m); err != nil {
			t.Fatal(name, err)
		}
		if text, mentions := d.readText(m); text != x.want || !slices.Equal(mentions, x.mentions) {
			t.Errorf("%s = %q, %+v", name, text, mentions)
		}
	}
}

func TestAForwardAndAVoiceMessage(t *testing.T) {
	t.Parallel()
	s := start(t)
	events, _ := s.run(t, s.connector())
	s.tell("MESSAGE_CREATE", s.write(direct, alice, "", fields{
		"message_reference": fields{"message_id": "9"}, "message_snapshots": []fields{{"message": fields{"content": "The plan"}}},
	}))
	if m := nextOf[connector.MessageReceived](t, events); m.Body != "The plan" || m.ForwardedFrom == "" || m.ReplyTo != "" {
		t.Errorf("forward = %+v", m)
	}
	s.tell("MESSAGE_CREATE", s.write(direct, alice, "", fields{
		"flags": voiceFlag, "attachments": []fields{{"filename": "voice.ogg", "content_type": "audio/ogg", "size": 9, "url": "https://cdn.discordapp.com/v", "duration_secs": 1.5}},
	}))
	want := connector.File{Name: "voice.ogg", MediaType: "audio/ogg", Size: 9, Remote: "https://cdn.discordapp.com/v", Voice: true, Duration: 1500 * time.Millisecond}
	if m := nextOf[connector.MessageReceived](t, events); len(m.Files) != 1 || m.Files[0].Remote != want.Remote || !m.Files[0].Voice || m.Files[0].Duration != want.Duration {
		t.Errorf("voice message = %+v", m)
	}
}

func TestLevel(t *testing.T) {
	t.Parallel()
	past, future := time.Now().Add(-time.Hour).Format(time.RFC3339), time.Now().Add(time.Hour).Format(time.RFC3339)
	for name, x := range map[string]struct {
		guild, settings string
		want            level
	}{
		"the usual level":          {`{}`, ``, allMessages},
		"the level of the server":  {`{"default_message_notifications":1}`, ``, onlyMentions},
		"a large server":           {`{"member_count":5000}`, ``, onlyMentions},
		"a choice, large server":   {`{"member_count":5000}`, `{"message_notifications":0}`, allMessages},
		"nothing":                  {`{}`, `{"message_notifications":2}`, noMessages},
		"muted":                    {`{}`, `{"muted":true,"message_notifications":0}`, onlyMentions},
		"muted, and nothing":       {`{}`, `{"muted":true,"message_notifications":2}`, noMessages},
		"muted before":             {`{}`, `{"muted":true,"mute_config":{"end_time":"` + past + `"}}`, allMessages},
		"muted for an hour":        {`{}`, `{"muted":true,"mute_config":{"end_time":"` + future + `"}}`, onlyMentions},
		"the choice of a channel":  {`{}`, `{"message_notifications":2,"channel_overrides":[{"channel_id":"401","message_notifications":0}]}`, allMessages},
		"the choice of a category": {`{}`, `{"message_notifications":0,"channel_overrides":[{"channel_id":"401","message_notifications":3},{"channel_id":"399","message_notifications":1}]}`, onlyMentions},
		"a muted category":         {`{}`, `{"message_notifications":0,"channel_overrides":[{"channel_id":"399","muted":true,"message_notifications":3}]}`, onlyMentions},
	} {
		d := newDirectory(me)
		var g guild
		if err := json.Unmarshal([]byte(x.guild), &g); err != nil {
			t.Fatal(err)
		}
		g.ID, g.Channels = climb, []channel{{ID: "399"}, {ID: general, ParentID: "399"}}
		d.keepGuild(g)
		if x.settings != "" {
			var s guildSettings
			if err := json.Unmarshal([]byte(x.settings), &s); err != nil {
				t.Fatal(err)
			}
			s.GuildID = climb
			d.keepSettings(s)
		}
		c, _ := d.channel(general)
		if got := d.level(c); got != x.want {
			t.Errorf("%s = %d, want %d", name, got, x.want)
		}
		if x.want == noMessages && d.shows(message{Mentions: []user{{ID: me}}}, c) {
			t.Errorf("%s: Tutti shows a mention", name)
		}
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.run(t, d)
	for i := range page + 1 {
		s.write(rules, bob, strconv.Itoa(i), nil)
	}
	first, err := d.Older(t.Context(), rules, connector.Place{At: time.Now()})
	if err != nil || len(first.Events) != page || first.Next == nil {
		t.Fatalf("the first page has %d events and continues at %v, %v", len(first.Events), first.Next, err)
	}
	last, err := d.Older(t.Context(), rules, *first.Next)
	if err != nil || len(last.Events) != 1 || last.Next != nil {
		t.Fatalf("the last page = %+v, %v", last, err)
	}
	if m := last.Events[0].(connector.MessageReceived); m.Body != "0" {
		t.Errorf("the oldest message = %+v", m)
	}
	s.refuse("GET /channels/402/messages", 500, "")
	if _, err := d.Older(t.Context(), rules, *first.Next); err == nil {
		t.Error("a problem has no error")
	}
	s.refuse("GET /channels/9", 500, "")
	if _, err := d.Older(t.Context(), "9", *first.Next); err == nil {
		t.Error("an unknown chat has no error")
	}
}

func TestOpenDirect(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.run(t, d)
	for address, want := range map[string]string{alice: direct, bob: "310"} {
		if got, err := d.OpenDirect(t.Context(), address); err != nil || got != want {
			t.Errorf("%s opens %q, %v", address, got, err)
		}
	}
}

func TestOnlyASelectedMentionNotifies(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	at := func(start, length int, m connector.Mention) connector.Mention {
		m.Part = core.Part{Start: start, Length: length}
		return m
	}
	for name, x := range map[string]struct {
		body     string
		mentions []connector.Mention
		want     string
	}{
		"a text of another person": {
			"@everyone look, <@21>", nil,
			`{"content":"@everyone look, \u003c@21\u003e","allowed_mentions":{"parse":[],"users":[],"replied_user":true}`,
		},
		"everyone": {
			"@everyone look",
			[]connector.Mention{at(0, 9, connector.Mention{Everyone: true})},
			`{"content":"@everyone look","allowed_mentions":{"parse":["everyone"],"users":[],"replied_user":true}`,
		},
		"the same person two times": {
			"@bob @bob",
			[]connector.Mention{at(0, 4, connector.Mention{Address: bob}), at(5, 4, connector.Mention{Address: bob})},
			`{"content":"\u003c@21\u003e \u003c@21\u003e","allowed_mentions":{"parse":[],"users":["21"],"replied_user":true}`,
		},
	} {
		if _, err := d.Send(t.Context(), connector.Outgoing{ConversationID: group, Body: x.body, Mentions: x.mentions}); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(t.Context(), connector.Edit{ConversationID: group, ExternalID: "9", Body: x.body, Mentions: x.mentions}); err != nil {
			t.Fatal(err)
		}
		for _, request := range []string{"POST /channels/301/messages ", "PATCH /channels/301/messages/9 "} {
			all := s.called(request)
			if got := strings.TrimPrefix(all[len(all)-1], request); !strings.HasPrefix(got, strings.TrimSuffix(x.want, "}")) {
				t.Errorf("%s, %s = %s", name, request, got)
			}
		}
	}
}

func TestSendDoesNotRepeat(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	const post = "POST /channels/300/messages"
	send := func(m connector.Outgoing) error {
		m.ConversationID, m.Body = direct, "Hello"
		_, err := d.Send(t.Context(), m)
		return err
	}
	for name, x := range map[string]struct {
		status     int
		body, want string
	}{
		"no answer":           {-1, "", "no answer tells"},
		"a problem":           {502, "", "no answer tells"},
		"a refusal":           {403, `{"code":50007}`, "does not accept your messages"},
		"an unknown refusal":  {400, `{"code":1,"message":"No"}`, "answers 400: No"},
		"a captcha":           {400, `{"captcha_key":["captcha-required"]}`, "asks if you are a person"},
		"too many messages":   {429, `{"retry_after":60}`, "wait 60 seconds"},
		"an account to check": {403, `{"code":40002}`, "stopped this account"},
	} {
		s.refuse(post, x.status, x.body)
		if err := send(connector.Outgoing{}); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if got := s.called(post); len(got) != 0 {
		t.Errorf("Tutti sent a message again: %v", got)
	}
	s.refuse(post, 429, `{"retry_after":0.001}`)
	if err := send(connector.Outgoing{}); err != nil || len(s.called(post)) != 1 {
		t.Errorf("after a short wait = %v, %v", err, s.called(post))
	}
}

func TestAFileThatDoesNotLeave(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	for name, prepare := range map[string]func(){
		"a refusal":   func() { s.refuse("POST /channels/300/attachments", 413, `{"code":40005}`) },
		"no place":    func() { s.refuse("POST /channels/300/attachments", 200, `{}`) },
		"not stored":  func() { s.refuse("PUT /upload/0", 500, "") },
		"no answer":   func() { s.refuse("PUT /upload/0", -1, "") },
		"not safe":    func() { s.upload = "http://uploads.example.com" },
		"not a place": func() { s.upload = "https://%" },
	} {
		prepare()
		if _, err := d.Send(t.Context(), connector.Outgoing{ConversationID: direct, Files: []connector.File{{Name: "a"}}}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := s.called("POST /channels/300/messages"); len(got) != 0 {
		t.Errorf("a message left without its file: %v", got)
	}
}

func TestDownload(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.files["/a"] = []byte("data")
	if data, err := d.Download(t.Context(), "https://cdn.discordapp.com/a?ex=1"); err != nil || string(data) != "data" {
		t.Errorf("a file with an old address = %q, %v", data, err)
	}
	s.refuse("POST /attachments/refresh-urls", 500, "")
	for _, address := range []string{"https://cdn.discordapp.com/a?ex=1", "https://example.com/a", "http://cdn.discordapp.com/a", ":"} {
		if _, err := d.Download(t.Context(), address); err == nil {
			t.Errorf("%s has a file", address)
		}
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.run(t, d)
	for want, r := range map[string]connector.PhotoRequest{"face": {Address: alice}, "trip": {ConversationID: group}, "peak": {ConversationID: rules}} {
		if p, err := d.Photo(t.Context(), r); err != nil || string(p.Data) != want {
			t.Errorf("photo of %+v = %+v, %v", r, p, err)
		}
	}
	if p, err := d.Photo(t.Context(), connector.PhotoRequest{ConversationID: direct}); err != nil || p.Version != "" {
		t.Errorf("no photo = %+v, %v", p, err)
	}
	s.files["/avatars/30/face30.png"] = []byte("dan")
	if p, err := d.Photo(t.Context(), connector.PhotoRequest{Address: "30"}); err != nil || string(p.Data) != "dan" {
		t.Errorf("photo of a new person = %+v, %v", p, err)
	}
	s.refuse("GET /users/31", 404, "")
	if _, err := d.Photo(t.Context(), connector.PhotoRequest{Address: "31"}); err == nil {
		t.Error("nobody has a photo")
	}
}

func TestGroups(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.run(t, d)
	if id, err := d.CreateGroup(t.Context(), "Two", []string{alice, bob}); err != nil || id != "311" {
		t.Errorf("group = %q, %v", id, err)
	}
	if got := s.called("POST /users/@me/channels"); got[0] != `POST /users/@me/channels {"recipients":["20","21"]}` {
		t.Errorf("group = %v", got)
	}
	for _, problem := range []string{"POST /users/@me/channels", "PUT /channels/311/recipients/20", "PATCH /channels/311"} {
		s.refuse(problem, 403, "")
		if _, err := d.CreateGroup(t.Context(), "One", []string{alice}); err == nil {
			t.Errorf("a group without %s", problem)
		}
	}
	if err := d.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: general, Leave: true}); err == nil {
		t.Error("Tutti leaves a channel of a server")
	}
	if got := s.called("DELETE"); len(got) != 0 {
		t.Errorf("a channel changed: %v", got)
	}
	s.refuse("GET /channels/9", 404, "")
	if err := d.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "9", Leave: true}); err == nil {
		t.Error("Tutti leaves an unknown group")
	}
}

func TestTheEndOfABlockKeepsAFriend(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	s.ready["relationships"] = []fields{{"id": alice, "type": 1}}
	s.run(t, d)
	if err := d.SetBlocked(t.Context(), alice, false); err != nil || len(s.called("DELETE")) != 0 {
		t.Errorf("Tutti ended a friendship: %v, %v", err, s.called("DELETE"))
	}
	s.refuse("PUT /users/@me/relationships/20", 500, "")
	if err := d.SetBlocked(t.Context(), alice, true); err == nil {
		t.Error("a problem has no error")
	}
}

func TestDeleteOfAMessageThatIsGone(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.connector()
	for status, wrong := range map[int]bool{404: false, 403: true} {
		s.refuse("DELETE /channels/300/messages/9", status, "")
		if err := d.Delete(t.Context(), direct, "9"); (err != nil) != wrong {
			t.Errorf("status %d = %v", status, err)
		}
	}
}
