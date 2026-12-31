package hub

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/translate"
)

// chatExtras fills the parts of a chat in the list that are not in its row.
type chatExtras struct {
	flags    map[string]db.ChatFlag
	unread   map[string]int32
	vip      map[string]bool
	failed   map[string]db.ListFailedChatsRow
	files    map[string]time.Time
	sections []core.Section
}

func (h *Hub) chatExtras(ctx context.Context, flags map[string]db.ChatFlag, closed []string) (chatExtras, error) {
	x := chatExtras{flags: flags, unread: map[string]int32{}, vip: map[string]bool{}, failed: map[string]db.ListFailedChatsRow{}, files: map[string]time.Time{}}
	unread, err := h.q.ListUnreadCounts(ctx, db.ListUnreadCountsParams{OwnerID: h.ownerID, Closed: closed})
	if err != nil {
		return x, err
	}
	for _, r := range unread {
		x.unread[r.ChatID], x.vip[r.ChatID] = r.Unread, r.Vip
	}
	failed, err := h.q.ListFailedChats(ctx, db.ListFailedChatsParams{OwnerID: h.ownerID, Closed: closed})
	if err != nil {
		return x, err
	}
	for _, r := range failed {
		x.failed[r.ChatID] = r
	}
	sections, err := h.sections(ctx)
	for _, s := range sections {
		x.sections = append(x.sections, core.Section{ID: s.ID, Networks: s.Networks, Quiet: s.Quiet})
	}
	return x, err
}

func (h *Hub) addLastFiles(ctx context.Context, x chatExtras, closed []string) error {
	rows, err := h.q.ListLastFiles(ctx, db.ListLastFilesParams{OwnerID: h.ownerID, Closed: closed})
	for _, r := range rows {
		x.files[r.ChatID] = r.LastAt
	}
	return err
}

func (x chatExtras) fill(c *tuttiv1.Chat, ids ...string) error {
	byHand := false
	var failed db.ListFailedChatsRow
	for _, id := range ids {
		c.Unread += x.unread[id]
		if f := x.failed[id]; f.SentAt.After(failed.SentAt) {
			failed = f
		}
		c.VipUnread = c.VipUnread || x.vip[id] && !c.Flags.GetHidden()
		if at, ok := x.files[id]; ok && at.After(c.LastFileAt.AsTime()) {
			c.LastFileAt = timestamppb.New(at)
		}
		if f := x.flags[id]; f.SectionByHand && !byHand {
			byHand, c.SectionByHand, c.SectionId = true, true, value(f.SectionID)
		}
	}
	c.Failed, c.FailedNetwork = failed.Network != "", failed.Network
	if !byHand {
		c.SectionId = core.SectionOf(x.sections, c.Networks)
	}
	var err error
	c.Options, err = readChatOptions(x.flags[ids[0]])
	return err
}

func readChatOptions(f db.ChatFlag) (*tuttiv1.ChatOptions, error) {
	out := &tuttiv1.ChatOptions{}
	if len(f.Options) == 0 {
		return out, nil
	}
	err := protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(f.Options, out)
	return out, err
}

// mutedNow is true when the chat is muted for ever, or for a time that is not over.
func mutedNow(f db.ChatFlag, o *tuttiv1.ChatOptions) bool {
	return f.Muted || o.MutedUntil != nil && time.Now().Before(o.MutedUntil.AsTime())
}

func writeChatOptions(ctx context.Context, q *db.Queries, ownerID, chatID string, options *tuttiv1.ChatOptions) error {
	text, err := protojson.Marshal(options)
	if err != nil {
		return err
	}
	return q.SetChatOptions(ctx, db.SetChatOptionsParams{OwnerID: ownerID, ChatID: chatID, Options: text})
}

func (h *Hub) chatOptions(ctx context.Context, chatID string) (*tuttiv1.ChatOptions, error) {
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	return readChatOptions(flags[chatID])
}

// SetChatOptions implements the API.
func (h *Hub) SetChatOptions(ctx context.Context, r *tuttiv1.SetChatOptionsRequest) (*tuttiv1.SetChatOptionsResponse, error) {
	o := r.Options
	if o == nil || tuttiv1.AssistantLevel_name[int32(o.Assistant)] == "" {
		return nil, invalid("the options are missing or unknown")
	}
	if _, ok := core.FindNetwork(o.ReplyBy); o.ReplyBy != "" && !ok {
		return nil, invalid("unknown network %q", o.ReplyBy)
	}
	if r.GetTeamId() != "" && o.Assistant > tuttiv1.AssistantLevel_ASSISTANT_LEVEL_DRAFT {
		return nil, invalid("in a team, the assistant writes only when you ask for it")
	}
	if r.GetTeamId() != "" && o.Vip {
		return nil, invalid("only a person can be a VIP")
	}
	if err := checkFonts(o.Font); err != nil {
		return nil, err
	}
	if o.TranslateInto != "" && o.TranslateInto != core.NoTranslation && !translate.Known(o.TranslateInto) {
		return nil, invalid("Tutti does not know the language %q", o.TranslateInto)
	}
	if tuttiv1.SaveFiles_name[int32(o.SaveFiles)] == "" {
		return nil, invalid("unknown choice of files")
	}
	if err := checkBackground(o.Background); err != nil {
		return nil, err
	}
	if o.TextPx != 0 && (o.TextPx < minTextPx || o.TextPx > maxTextPx) {
		return nil, invalid("the size of the text must be %d to %d", minTextPx, maxTextPx)
	}
	if n := o.GetUndoSendSeconds(); n < 0 || n > maxUndoSeconds {
		return nil, invalid("the time to undo must be 0 to %d seconds", maxUndoSeconds)
	}
	if err := checkLanguages(o.ReplyLanguages); err != nil {
		return nil, err
	}
	if o.AssistantLimit = strings.TrimSpace(o.AssistantLimit); len([]rune(o.AssistantLimit)) > maxLimitText {
		return nil, invalid("the limit of the assistant can have %d characters", maxLimitText)
	}
	if err := checkKeepDays(o.KeepDays); err != nil {
		return nil, err
	}
	if r.AllSpaces {
		ctx = everywhere(ctx)
	}
	before, err := h.chatOptions(ctx, r.GetPersonId()+r.GetTeamId())
	if err != nil {
		return nil, err
	}
	err = h.changeChat(ctx, r.GetPersonId(), r.GetTeamId(), func(q *db.Queries, id string) error {
		return writeChatOptions(ctx, q, h.ownerID, id, o)
	})
	if err == nil && ((before.KeepDays == nil) != (o.KeepDays == nil) || before.GetKeepDays() != o.GetKeepDays()) {
		err = h.deleteOld(ctx)
	}
	return &tuttiv1.SetChatOptionsResponse{}, err
}

func protoSection(s db.Section) *tuttiv1.Section {
	return &tuttiv1.Section{Id: s.ID, Name: s.Name, Emoji: s.Emoji, Networks: s.Networks, Quiet: s.Quiet}
}

// pinnedID is the place of the pinned chats in the order of the sections.
const pinnedID = "pinned"

// inQuietSection tells if the chat of a notification is in a section that is
// silent at night and on weekends. The pinned chats are such a section too.
func (h *Hub) inQuietSection(ctx context.Context, s *tuttiv1.Settings, n news, flags map[string]db.ChatFlag) (bool, error) {
	if s.QuietPinned && flags[cmp.Or(n.teamID, n.personID)].Pinned {
		return true, nil
	}
	sections, err := h.sections(ctx)
	if err != nil || !slices.ContainsFunc(sections, func(s db.Section) bool { return s.Quiet }) {
		return false, err
	}
	// Only the section of the chat counts here, and not its unread messages.
	extras := chatExtras{flags: flags}
	for _, s := range sections {
		extras.sections = append(extras.sections, core.Section{ID: s.ID, Networks: s.Networks, Quiet: s.Quiet})
	}
	c, ids := &tuttiv1.Chat{}, []string{n.personID}
	if n.teamID == "" {
		persons, err := h.persons(ctx, ids)
		if err != nil {
			return false, err
		}
		c.Networks = h.personNetworks(persons[n.personID])
	} else {
		dir, err := h.loadTeams(ctx)
		if err != nil {
			return false, err
		}
		ids = dir.chatOf(n.teamID)
		c.Networks = dir.networks(ids)
	}
	if err := extras.fill(c, ids...); err != nil {
		return false, err
	}
	return slices.ContainsFunc(extras.sections, func(s core.Section) bool { return s.Quiet && s.ID == c.SectionId }), nil
}

// ListSections implements the API.
func (h *Hub) ListSections(ctx context.Context, _ *tuttiv1.ListSectionsRequest) (*tuttiv1.ListSectionsResponse, error) {
	rows, err := h.sections(ctx)
	res := &tuttiv1.ListSectionsResponse{}
	for _, s := range rows {
		res.Sections = append(res.Sections, protoSection(s))
	}
	if err != nil {
		return nil, err
	}
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	res.PinnedAt, err = h.q.CountSectionsBeforePinned(ctx, db.CountSectionsBeforePinnedParams{OwnerID: h.ownerID, SpaceID: optional(space)})
	return res, err
}

// SaveSection implements the API.
func (h *Hub) SaveSection(ctx context.Context, r *tuttiv1.SaveSectionRequest) (*tuttiv1.SaveSectionResponse, error) {
	name := strings.TrimSpace(r.Section.GetName())
	if name == "" || len(name) > 100 || len(r.Section.GetEmoji()) > 64 {
		return nil, invalid("the section needs a name of 1 to 100 characters")
	}
	for _, n := range r.Section.Networks {
		if _, ok := core.FindNetwork(n); !ok {
			return nil, invalid("unknown network %q", n)
		}
	}
	id := r.Section.Id
	if id == "" {
		id = newID()
	}
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.q.SaveSection(ctx, db.SaveSectionParams{
		ID: id, OwnerID: h.ownerID, Name: name, Emoji: r.Section.Emoji, Networks: list(r.Section.Networks), Quiet: r.Section.Quiet, SpaceID: optional(space),
	})
	if err != nil {
		return nil, found(err, "section")
	}
	h.bus.directory()
	return &tuttiv1.SaveSectionResponse{Section: protoSection(s)}, nil
}

// DeleteSection implements the API.
func (h *Hub) DeleteSection(ctx context.Context, r *tuttiv1.DeleteSectionRequest) (*tuttiv1.DeleteSectionResponse, error) {
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.ReleaseSection(ctx, db.ReleaseSectionParams{OwnerID: h.ownerID, SectionID: &r.SectionId}); err != nil {
			return err
		}
		if err := q.ForgetSectionOptions(ctx, db.ForgetSectionOptionsParams{OwnerID: h.ownerID, SectionID: r.SectionId}); err != nil {
			return err
		}
		n, err := q.DeleteSection(ctx, db.DeleteSectionParams{OwnerID: h.ownerID, ID: r.SectionId})
		if err == nil && n == 0 {
			err = found(pgx.ErrNoRows, "section")
		}
		return err
	})
	h.bus.directory()
	return &tuttiv1.DeleteSectionResponse{}, err
}

// OrderSections implements the API.
func (h *Hub) OrderSections(ctx context.Context, r *tuttiv1.OrderSectionsRequest) (*tuttiv1.OrderSectionsResponse, error) {
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		for i, id := range r.SectionIds {
			at := int32(i) //nolint:gosec // A short list.
			var err error
			switch {
			case id != pinnedID:
				err = q.OrderSection(ctx, db.OrderSectionParams{OwnerID: h.ownerID, ID: id, Position: at})
			case space == everything:
				err = q.OrderPinned(ctx, db.OrderPinnedParams{ID: h.ownerID, PinnedPosition: at})
			default:
				err = q.OrderSpacePinned(ctx, db.OrderSpacePinnedParams{OwnerID: h.ownerID, ID: space, PinnedPosition: at})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	h.bus.directory()
	return &tuttiv1.OrderSectionsResponse{}, err
}

// SetChatSection implements the API.
func (h *Hub) SetChatSection(ctx context.Context, r *tuttiv1.SetChatSectionRequest) (*tuttiv1.SetChatSectionResponse, error) {
	p := db.SetChatSectionParams{OwnerID: h.ownerID}
	if !r.Automatic {
		p.SectionByHand, p.SectionID = true, optional(r.SectionId)
	}
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	err = h.changeChat(ctx, r.GetPersonId(), r.GetTeamId(), func(q *db.Queries, id string) error {
		p.ChatID = id
		return setSection(ctx, q, space, p)
	})
	return &tuttiv1.SetChatSectionResponse{}, err
}

const (
	maxUndoSeconds = 60
	maxLimitText   = 1000 // The field has 200, and a merge joins the limits of the chats.
	maxWords       = 50
	minTextPx      = 12
	maxTextPx      = 22
)

func checkQuiet(q *tuttiv1.QuietHours) error {
	if q.GetStartMinute() < 0 || q.GetStartMinute() >= 24*60 || q.GetEndMinute() < 0 || q.GetEndMinute() >= 24*60 {
		return invalid("the quiet hours must be times of one day")
	}
	return nil
}

func knownLevel(l tuttiv1.AssistantLevel) bool { return tuttiv1.AssistantLevel_name[int32(l)] != "" }

var pictureID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func checkBackground(b *tuttiv1.Background) error {
	if b.GetFade() < 0 || b.GetFade() > 90 {
		return invalid("the color can cover 0 to 90 percent of the picture")
	}
	if id := b.GetPictureId(); id != "" && !pictureID.MatchString(id) {
		return invalid("the picture has a wrong ID")
	}
	return nil
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func checkColors(c *tuttiv1.Colors) error {
	for _, x := range []string{c.GetHighlight(), c.GetBackground(), c.GetList(), c.GetText(), c.GetMyMessages(), c.GetOtherMessages()} {
		if x != "" && !hexColor.MatchString(x) {
			return invalid("a color looks like #1A2B3C, not %q", x)
		}
	}
	return nil
}

func checkLanguages(list []string) error {
	if len(list) > 20 {
		return invalid("20 languages at most")
	}
	for _, l := range list {
		// The model gets this text, so it can only be a name.
		if n := len(strings.TrimSpace(l)); n == 0 || len(l) > 40 {
			return invalid("a language needs a name of 1 to 40 characters")
		}
	}
	return nil
}

const (
	maxViews         = 20
	maxEmptySections = 200
	maxReplyLanguage = 50
)

// checkSettings refuses values that the other parts of the hub cannot use.
func checkSettings(s *tuttiv1.Settings) error {
	if err := checkFonts(s.Font, s.MessageFont, s.EmailFont, s.CodeFont); err != nil {
		return err
	}
	if s.UndoSendSeconds < 0 || s.UndoSendSeconds > maxUndoSeconds {
		return invalid("the time to undo must be 0 to %d seconds", maxUndoSeconds)
	}
	for _, x := range []struct {
		name            string
		value, from, to int32
	}{
		{"the size of the text", s.TextPx, minTextPx, maxTextPx},
		{"the round corners", s.GetCorners(), 0, 24},
		{"the width of the chat list", s.ListWidth, 280, 460},
		{"the longest line", s.LineWidth, 360, 960},
		{"the minutes of a group", s.GetGroupMinutes(), 0, 60},
		{"the days before the archive", s.ArchiveAfterDays, 0, 365},
		{"the days before a message goes away", s.KeepDays, minKeepDays, maxKeepDays},
		{"the days before a photo goes to the camera roll", s.CameraRollAfterDays, 0, maxRollDays},
		{"the number of new tries", s.SendTries, 0, maxSendTries},
		{"the minutes before the lock", s.LockMinutes, -1, 60},
		{"the distance of a swipe", s.SwipeDistance, 15, 60},
		{"the distance of a long swipe", s.LongSwipe, 40, 90},
		{"the time to undo a gesture", s.GetGestureUndoSeconds(), 0, 30},
	} {
		if x.value != 0 && (x.value < x.from || x.value > x.to) {
			return invalid("%s must be %d to %d", x.name, x.from, x.to)
		}
	}
	if _, err := time.LoadLocation(s.TimeZone); err != nil {
		return invalid("unknown time zone %q", s.TimeZone)
	}
	if len(s.ReplyLanguage) > maxReplyLanguage {
		return invalid("the language of the replies is too long")
	}
	for _, order := range s.SectionOrders {
		if tuttiv1.ChatOrder_name[int32(order)] == "" {
			return invalid("unknown order of the chats")
		}
	}
	if len(s.EmptySections) > maxEmptySections {
		return invalid("there are too many sections")
	}
	if len(s.QuickReactions) > 5 {
		return invalid("5 quick reactions at most")
	}
	for _, e := range s.QuickReactions {
		if e == "" || len(e) > 40 || strings.ContainsFunc(e, unicode.IsSpace) {
			return invalid("a quick reaction must be one emoji")
		}
	}
	if err := checkLanguages(s.Languages); err != nil {
		return err
	}
	if s.TranslateInto != "" && s.TranslateInto != core.DeviceLanguage && !translate.Known(s.TranslateInto) {
		return invalid("Tutti does not know the language %q", s.TranslateInto)
	}
	if len(s.Css) > core.MaxCSS {
		return invalid("your own CSS is longer than %d characters", core.MaxCSS)
	}
	if part := core.CSSLoads(s.Css); part != "" {
		return invalid("your own CSS cannot have %q, because it can load a file", part)
	}
	if len(s.Views) > maxViews {
		return invalid("there are more than %d filters", maxViews)
	}
	for _, v := range s.Views {
		if strings.TrimSpace(v.Name) == "" || len(v.Name) > 60 || strings.TrimSpace(v.Query) == "" || len(v.Query) > 300 {
			return invalid("a filter needs a short name and a rule")
		}
	}
	if len(s.ActivityTabs) > maxViews {
		return invalid("there are more than %d tabs", maxViews)
	}
	for _, t := range s.ActivityTabs {
		if strings.TrimSpace(t.Name) == "" || len(t.Name) > 60 {
			return invalid("a tab needs a short name")
		}
	}
	if len(s.Language) > 50 {
		return invalid("the name of the language is too long")
	}
	if err := checkColors(s.Colors); err != nil {
		return err
	}
	if err := checkBackground(s.Background); err != nil {
		return err
	}
	n := s.Notifications
	if err := checkQuiet(n.GetQuiet()); err != nil {
		return err
	}
	if err := checkNotifications(n); err != nil {
		return err
	}
	for kind := range n.GetWays() {
		known := false
		for _, k := range core.NewsKinds {
			known = known || string(k) == kind
		}
		if !known {
			return invalid("unknown notification %q", kind)
		}
	}
	if a := s.Assistant; a != nil && (!knownLevel(a.Level) || a.MaxMessagesADay < 0 || a.MaxMessagesADay > 1000) {
		return invalid("the assistant can send 0 to 1000 messages a day")
	}
	if err := checkNetworks(s); err != nil {
		return err
	}
	for id, rule := range s.NetworkRules {
		if _, ok := core.FindNetwork(id); !ok {
			return invalid("unknown network %q", id)
		}
		if n := rule.GetUndoSendSeconds(); n < 0 || n > maxUndoSeconds || !knownLevel(rule.Assistant) || tuttiv1.SaveFiles_name[int32(rule.SaveFiles)] == "" || len(rule.ReplyLanguage) > maxReplyLanguage {
			return invalid("a rule of %s is not valid", core.Label(id))
		}
		if err := checkKeepDays(rule.KeepDays); err != nil {
			return err
		}
		if err := checkQuiet(rule.Quiet); err != nil {
			return err
		}
	}
	return nil
}
