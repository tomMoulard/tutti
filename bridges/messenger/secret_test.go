package main

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	armadillo "go.mau.fi/whatsmeow/proto"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	watypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func received(chat, from int64, id string, m armadillo.MessageApplicationSub) *events.FBMessage {
	where := watypes.MessageSource{Chat: jid(chat), Sender: jid(from), IsFromMe: from == me}
	if chat >= group {
		where.Chat, where.IsGroup = watypes.NewJID(number(chat), watypes.GroupServer), true
	}
	return &events.FBMessage{Info: watypes.MessageInfo{MessageSource: where, ID: id, Timestamp: time.Now()}, Message: m, FBApplication: &waMsgApplication.MessageApplication{}}
}

func say(body string) *waConsumerApplication.ConsumerApplication {
	return wrap(&waConsumerApplication.ConsumerApplication_Content_MessageText{MessageText: &waCommon.MessageText{Text: &body}})
}

func only(content *waArmadilloApplication.Armadillo_Content) *waArmadilloApplication.Armadillo {
	return &waArmadilloApplication.Armadillo{Payload: &waArmadilloApplication.Armadillo_Payload{Payload: &waArmadilloApplication.Armadillo_Payload_Content{Content: content}}}
}

func carry(mediaType string) *waMediaTransport.WAMediaTransport {
	return &waMediaTransport.WAMediaTransport{
		Integral: &waMediaTransport.WAMediaTransport_Integral{DirectPath: proto.String("/f")}, Ancillary: &waMediaTransport.WAMediaTransport_Ancillary{Mimetype: &mediaType, FileLength: proto.Uint64(4)},
	}
}

func imageOf(mediaType string) *waMediaTransport.ImageTransport {
	return &waMediaTransport.ImageTransport{Integral: &waMediaTransport.ImageTransport_Integral{Transport: carry(mediaType)}}
}

func videoOf(mediaType string) *waMediaTransport.VideoTransport {
	return &waMediaTransport.VideoTransport{Integral: &waMediaTransport.VideoTransport_Integral{Transport: carry(mediaType)}, Ancillary: &waMediaTransport.VideoTransport_Ancillary{Seconds: proto.Uint32(3)}}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Each kind of encrypted message has a translation.
func TestSecretContent(t *testing.T) {
	t.Parallel()
	g, _ := ready(t, nil)
	picture := &waConsumerApplication.ConsumerApplication_ImageMessage{Caption: &waCommon.MessageText{Text: proto.String("look")}}
	must(t, picture.Set(imageOf("image/jpeg")))
	film := &waConsumerApplication.ConsumerApplication_VideoMessage{}
	must(t, film.Set(videoOf("video/mp4")))
	voice := &waConsumerApplication.ConsumerApplication_AudioMessage{PTT: proto.Bool(true)}
	must(t, voice.Set(&waMediaTransport.AudioTransport{Integral: &waMediaTransport.AudioTransport_Integral{Transport: carry("audio/mp4")}}))
	plan := &waConsumerApplication.ConsumerApplication_DocumentMessage{FileName: proto.String("plan.pdf")}
	must(t, plan.Set(&waMediaTransport.DocumentTransport{Integral: &waMediaTransport.DocumentTransport_Integral{Transport: carry("application/pdf")}}))
	sticker, shop := &waConsumerApplication.ConsumerApplication_StickerMessage{}, &waConsumerApplication.ConsumerApplication_StickerMessage{}
	must(t, sticker.Set(&waMediaTransport.StickerTransport{Integral: &waMediaTransport.StickerTransport_Integral{Transport: carry("image/webp")}}))
	must(t, shop.Set(&waMediaTransport.StickerTransport{Ancillary: &waMediaTransport.StickerTransport_Ancillary{ReceiverFetchID: proto.String("5")}}))
	ravenPicture := &waArmadilloApplication.Armadillo_Content_RavenMessage{EphemeralType: waArmadilloApplication.Armadillo_Content_RavenMessage_VIEW_ONCE.Enum()}
	must(t, ravenPicture.SetImageMessage(imageOf("image/jpeg")))
	ravenFilm := &waArmadilloApplication.Armadillo_Content_RavenMessage{EphemeralType: waArmadilloApplication.Armadillo_Content_RavenMessage_KEEP_IN_CHAT.Enum()}
	must(t, ravenFilm.SetVideoMessage(videoOf("video/mp4")))
	gallery := &waArmadilloApplication.Armadillo_Content_ImageGalleryMessage{}
	must(t, gallery.Set([]*waMediaTransport.ImageTransport{imageOf("image/jpeg"), imageOf("image/png")}))
	location := &waCommon.MessageText{Text: proto.String("on my way")}
	post := &waArmadilloXMA.ExtendedContentMessage{MessageText: proto.String("read this"), TitleText: proto.String("A post"), Ctas: []*waArmadilloXMA.ExtendedContentMessage_CTA{{NativeURL: proto.String("https://x.org/")}}}

	for i, tt := range []struct {
		m    armadillo.MessageApplicationSub
		mine bool
		want string
	}{
		{say("hi"), false, "hi"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ExtendedTextMessage{ExtendedTextMessage: &waConsumerApplication.ConsumerApplication_ExtendedTextMessage{Text: &waCommon.MessageText{Text: proto.String("long")}}}), false, "long"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ImageMessage{ImageMessage: picture}), false, "look +picture.jpg image/jpeg"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ImageMessage{ImageMessage: &waConsumerApplication.ConsumerApplication_ImageMessage{}}), false, noFile},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_VideoMessage{VideoMessage: film}), false, " +video.mp4 video/mp4"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_AudioMessage{AudioMessage: voice}), false, " +sound.mp4 audio/mp4 voice"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_DocumentMessage{DocumentMessage: plan}), false, " +plan.pdf application/pdf"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_StickerMessage{StickerMessage: sticker}), false, " +sticker.webp image/webp"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_StickerMessage{StickerMessage: shop}), false, " +sticker.webp image/webp"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ViewOnceMessage{ViewOnceMessage: &waConsumerApplication.ConsumerApplication_ViewOnceMessage{ViewOnceContent: &waConsumerApplication.ConsumerApplication_ViewOnceMessage_VideoMessage{VideoMessage: film}}}), false, " +video.mp4 video/mp4 once"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ViewOnceMessage{ViewOnceMessage: &waConsumerApplication.ConsumerApplication_ViewOnceMessage{ViewOnceContent: &waConsumerApplication.ConsumerApplication_ViewOnceMessage_ImageMessage{ImageMessage: picture}}}), true, "look\n" + ownOnce},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_ViewOnceMessage{}), false, onlyThere},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_LocationMessage{LocationMessage: &waConsumerApplication.ConsumerApplication_LocationMessage{Location: &waConsumerApplication.ConsumerApplication_Location{Name: proto.String("Home"), DegreesLatitude: proto.Float64(1), DegreesLongitude: proto.Float64(2)}}}), false, "Home\nhttps://www.openstreetmap.org/?mlat=1.000000&mlon=2.000000"},
		{wrap(&waConsumerApplication.ConsumerApplication_Content_LiveLocationMessage{LiveLocationMessage: &waConsumerApplication.ConsumerApplication_LiveLocationMessage{Caption: location}}), false, "on my way\nhttps://www.openstreetmap.org/?mlat=0.000000&mlon=0.000000"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_RavenMessage_{RavenMessage: ravenPicture}}), false, " +picture.jpg image/jpeg once"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_RavenMessageMsgr{RavenMessageMsgr: ravenFilm}}), false, " +video.mp4 video/mp4"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_ImageGalleryMessage_{ImageGalleryMessage: gallery}}), false, " +picture.jpg image/jpeg +picture.png image/png"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_ExtendedContentMessage{ExtendedContentMessage: post}}), false, "read this\nA post\nhttps://x.org/"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_ScreenshotAction_{}}), false, "[A screenshot of this chat]"},
		{only(&waArmadilloApplication.Armadillo_Content{Content: &waArmadilloApplication.Armadillo_Content_BumpExistingMessage_{BumpExistingMessage: &waArmadilloApplication.Armadillo_Content_BumpExistingMessage{Key: &waCommon.MessageKey{ID: proto.String("9")}}}}), false, "[This message is in the chat again]"},
	} {
		from := int64(alice)
		if tt.mine {
			from = me
		}
		got, err := g.secretEvent(t.Context(), received(alice, from, "id"+number(int64(i)), tt.m))
		if err != nil || len(got) != 1 {
			t.Errorf("%d = %q, %v", i, text(got), err)
			continue
		}
		m := got[0].(connector.MessageReceived)
		if s := m.Body + shown(m.Files); s != tt.want {
			t.Errorf("%d = %q, want %q", i, s, tt.want)
		}
	}
}

func TestSecretEvents(t *testing.T) {
	t.Parallel()
	g, _ := ready(t, nil)
	do := func(e any, want string) {
		t.Helper()
		if got, err := g.secretEvent(t.Context(), e); err != nil || text(got) != want {
			t.Errorf("got %q, %v, want %q", text(got), err, want)
		}
	}
	key := &waCommon.MessageKey{ID: proto.String("1")}
	do(received(alice, alice, "1", say("hi")), "Alice to Alice: hi false")
	do(received(alice, me, "2", say("yes")), "me to Alice: yes false")
	do(received(alice, alice, "3", reactionTo(key, "❤")), "Alice ❤️ true on 1")
	do(received(alice, alice, "4", reactionTo(key, "")), "Alice ❤️ false on 1")
	do(received(alice, alice, "5", editOf(key, &waCommon.MessageText{Text: proto.String("hello")})), "edited 1 hello")
	do(received(alice, alice, "6", removalOf(key)), "deleted 1")
	do(received(alice, me, "7", nil), "")
	do(received(alice, me, "8", &waArmadilloApplication.Armadillo{}), "")
	do(received(alice, me, "8", &waConsumerApplication.ConsumerApplication{}), "")
	do(&events.FBMessage{}, "")
	answer := received(hidden, alice, "9", say("@1@msgr and @21"))
	answer.Message.(*waConsumerApplication.ConsumerApplication).GetPayload().GetContent().GetMessageText().MentionedJID = []string{"1@msgr", "21@msgr", "@"}
	answer.FBApplication.Metadata = &waMsgApplication.MessageApplication_Metadata{QuotedMessage: &waMsgApplication.MessageApplication_Metadata_QuotedMessage{StanzaID: proto.String("2"), Participant: proto.String("1@msgr")}}
	do(answer, "Alice to Messenger group of 0: @Ada and @Bob false mentioned")

	receipt := func(kind watypes.ReceiptType, own bool, ids ...string) *events.Receipt {
		return &events.Receipt{Type: kind, MessageIDs: ids, Timestamp: time.Now(), MessageSource: watypes.MessageSource{Chat: jid(alice), Sender: jid(alice), IsFromMe: own}}
	}
	do(receipt(watypes.ReceiptTypeRead, false, "2", "none"), "read 2 false")
	do(receipt(watypes.ReceiptTypeReadSelf, true, "1"), "read 1 true")
	do(receipt(watypes.ReceiptTypeRead, false, "none"), "")
	do(receipt(watypes.ReceiptTypeRead, false), "")
	do(receipt(watypes.ReceiptTypeDelivered, false, "2", "none"), "arrived 2 for Alice true")
	do(receipt(watypes.ReceiptTypeDelivered, true, "2"), "")
	do(&events.GroupInfo{JID: jid(5)}, "")

	// The second copy of a message can arrive before or after the line of Tutti.
	late := received(alice, alice, "20", say("secret"))
	do(lateMessage{late.Info}, "Alice to Alice: "+lateText+" false")
	do(late, "edited 20 secret")
	do(lateMessage{late.Info}, "")

	// Nobody changes the message of another person, or a message that is not here.
	mine := &waCommon.MessageKey{ID: proto.String("2"), FromMe: proto.Bool(true)}
	other := &waCommon.MessageText{Text: proto.String("I agree")}
	do(received(alice, alice, "40", editOf(mine, other)), "")
	do(received(alice, alice, "41", removalOf(mine)), "")
	do(received(alice, me, "42", editOf(mine, other)), "edited 2 I agree")
	do(received(hidden, alice, "43", removalOf(key)), "")
	do(received(alice, alice, "44", removalOf(&waCommon.MessageKey{ID: proto.String("none")})), "")
	do(received(alice, me, "20", say("not from Alice")), "")

	g.chats[alice].spam = true
	do(received(alice, alice, "30", say("buy")), "")
	if _, err := g.secretEvent(t.Context(), 5); err == nil {
		t.Error("an unknown event works")
	}
}

// The second copy of a message can arrive after a restart of Tutti.
func TestLateMessageAfterRestart(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	late := received(alice, alice, "20", say("secret"))
	for i, tt := range []struct {
		event any
		want  string
	}{{lateMessage{late.Info}, "Alice to Alice: " + lateText + " false"}, {late, "edited 20 secret"}} {
		g, s := start(t, folder, nil)
		_, err := g.table(t.Context(), s.first, false)
		must(t, err)
		if got, err := g.secretEvent(t.Context(), tt.event); err != nil || text(got) != tt.want {
			t.Errorf("%d = %q, %v, want %q", i, text(got), err, tt.want)
		}
	}
}

// Messenger repeats an event until the hub has it.
func TestSecretHandler(t *testing.T) {
	t.Parallel()
	g, s := start(t, t.TempDir(), nil)
	go func() {
		<-g.waitUp(t.Context())
		info := received(alice, alice, "21", nil).Info
		s.secret.emit(&events.UndecryptableMessage{Info: received(alice, alice, "22", nil).Info, DecryptFailMode: events.DecryptFailHide})
		s.secret.emit(&events.UndecryptableMessage{Info: info})
		s.secret.emit(&events.Disconnected{})
	}()
	if got, _ := run(t, g, lateText); strings.Count(got, lateText) != 1 {
		t.Errorf("events = %q", got)
	}
	// The Run ended, so nobody has this event.
	if s.secret.emit(received(alice, alice, "23", say("x"))) {
		t.Error("an event without a Run is accepted")
	}
}

func TestSecretText(t *testing.T) {
	t.Parallel()
	g, _ := ready(t, nil)
	body := "🎉 @Bob, @all and @x"
	part := func(word string) core.Part {
		i := strings.Index(body, word)
		return core.Part{Start: core.TextLength(body[:i]), Length: core.TextLength(word)}
	}
	m := writeText(body, []connector.Mention{{Part: part("@Bob"), Address: "21"}, {Part: part("@all"), Everyone: true}, {Part: part("@x"), Address: "x"}})
	if m.GetText() != "🎉 @21@msgr, @everyone and @x" || len(m.MentionedJID) != 1 {
		t.Errorf("text = %q for %v", m.GetText(), m.MentionedJID)
	}
	got, all := g.readText(m)
	if got != "🎉 @Bob, @everyone and @x" || len(all) != 2 || core.TextAt(got, all[0].Part) != "@Bob" || core.TextAt(got, all[1].Part) != "@everyone" || !all[1].Everyone {
		t.Errorf("read = %q, %+v", got, all)
	}
}

func TestFit(t *testing.T) {
	t.Parallel()
	for _, tt := range [][4]int{{0, 0, 400, 400}, {100, 50, 100, 50}, {800, 400, 400, 200}, {1, 4000, 1, 400}} {
		if w, h := fit(tt[0], tt[1]); int(w) != tt[2] || int(h) != tt[3] {
			t.Errorf("fit(%d, %d) = %d, %d", tt[0], tt[1], w, h)
		}
	}
	// The apps need the size of a picture.
	g, _ := ready(t, nil)
	var b bytes.Buffer
	must(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, 800, 400))))
	m, err := uploadSecret(t.Context(), g.secret, connector.File{MediaType: "image/png", Data: b.Bytes()})
	must(t, err)
	x, err := m.GetPayload().GetContent().GetImageMessage().Decode()
	if thumb := x.GetIntegral().GetTransport().GetAncillary().GetThumbnail(); err != nil || thumb.GetThumbnailWidth() != 400 || thumb.GetThumbnailHeight() != 200 {
		t.Errorf("thumbnail = %v, %v", thumb, err)
	}
}
