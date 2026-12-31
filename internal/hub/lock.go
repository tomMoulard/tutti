package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// UnlockHeader carries the token of an unlock.
const UnlockHeader = "Tutti-Unlock"

const (
	minPassphrase  = 6
	maxFailures    = 5
	failurePenalty = time.Minute
)

// The lock screen shows this text as it is, so it is a sentence. It is no
// constant, because the linter wants a small letter in the constant text of an error.
var waitText = "Wait 1 minute, then try again."

// locks holds the unlock tokens in memory, so a restart locks everything.
type locks struct {
	mu       sync.Mutex
	tokens   map[string]time.Time // Token to end of validity.
	failures int
	retryAt  time.Time
}

func (l *locks) valid(token string, extend time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	end, ok := l.tokens[token]
	if !ok || time.Now().After(end) {
		delete(l.tokens, token)
		return false
	}
	l.tokens[token] = time.Now().Add(extend)
	return true
}

func hashPassphrase(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, 2, 64<<10, 2, 32)
}

// checkPassphrase compares with the stored hash and slows down guesses.
func (h *Hub) checkPassphrase(s db.Setting, passphrase string) error {
	h.locks.mu.Lock()
	defer h.locks.mu.Unlock()
	if time.Now().Before(h.locks.retryAt) {
		return connect.NewError(connect.CodeResourceExhausted, errors.New(waitText))
	}
	if subtle.ConstantTimeCompare(hashPassphrase(passphrase, s.PassphraseSalt), s.PassphraseHash) != 1 {
		text := "This passphrase is not right. "
		switch h.locks.failures++; maxFailures - h.locks.failures {
		case 0:
			h.locks.failures, h.locks.retryAt = 0, time.Now().Add(failurePenalty)
			text += waitText
		case 1:
			text += "You can try 1 more time."
		default:
			text += fmt.Sprintf("You can try %d more times.", maxFailures-h.locks.failures)
		}
		return connect.NewError(connect.CodePermissionDenied, errors.New(text))
	}
	h.locks.failures = 0
	return nil
}

// tokenKey holds the token of a request that is not an API call.
type tokenKey struct{}

func requestToken(ctx context.Context) string {
	if token, ok := ctx.Value(tokenKey{}).(string); ok {
		return token
	}
	if info, ok := connect.CallInfoForHandlerContext(ctx); ok {
		return info.RequestHeader().Get(UnlockHeader)
	}
	return ""
}

func (h *Hub) unlocked(ctx context.Context) (bool, error) {
	token := requestToken(ctx)
	if token == "" {
		return false, nil
	}
	s, err := h.settingsRow(ctx)
	if err != nil {
		return false, err
	}
	options, err := readOptions(s)
	return h.locks.valid(token, autoLock(options)), err
}

// chatFlags returns the flags by person ID or team ID.
func (h *Hub) chatFlags(ctx context.Context) (map[string]db.ChatFlag, error) {
	rows, err := h.flagRows(ctx)
	out := make(map[string]db.ChatFlag, len(rows))
	for _, r := range rows {
		out[r.ChatID] = r
	}
	return out, err
}

// hiddenNow returns the persons and the teams that this request must not see.
func (h *Hub) hiddenNow(ctx context.Context) (map[string]bool, error) {
	return snapshot(ctx, h, h.readHidden)
}

func (h *Hub) readHidden(ctx context.Context) (map[string]bool, error) {
	if ok, err := h.unlocked(ctx); err != nil || ok {
		return map[string]bool{}, err
	}
	return h.allHidden(ctx)
}

// allHidden returns the hidden persons and teams, with or without an unlock.
// A message to all the devices, such as a notification, must use it.
func (h *Hub) allHidden(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	any := false
	for id, f := range flags {
		if f.Hidden {
			out[id], any = true, true
		}
	}
	if !any {
		return out, nil
	}
	// A new group with the same people is the same chat, so it is hidden too.
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	for _, chat := range dir.chats {
		for _, id := range chat {
			if out[id] {
				for _, other := range chat {
					out[other] = true
				}
				break
			}
		}
	}
	return out, nil
}

// hiddenFromAssistant returns the chats that the assistant must not read.
func (h *Hub) hiddenFromAssistant(ctx context.Context, s *tuttiv1.Settings) (map[string]bool, error) {
	if s.AssistantReadsHidden {
		return h.hiddenNow(ctx)
	}
	return h.allHidden(ctx)
}

// guard refuses a request for a hidden chat without an unlock.
func (h *Hub) guard(ctx context.Context, chatIDs ...string) error {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return err
	}
	for _, id := range chatIDs {
		if hidden[id] {
			return connect.NewError(connect.CodePermissionDenied, errors.New("this chat is hidden: unlock it first"))
		}
	}
	return h.guardSpace(ctx, "", chatIDs...)
}

// SetPassphrase implements the API.
func (h *Hub) SetPassphrase(ctx context.Context, r *tuttiv1.SetPassphraseRequest) (*tuttiv1.SetPassphraseResponse, error) {
	if len([]rune(r.New)) < minPassphrase {
		return nil, invalid("the passphrase needs %d characters or more", minPassphrase)
	}
	s, err := h.q.GetSettings(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if s.PassphraseHash != nil {
		if err := h.checkPassphrase(s, r.Current); err != nil {
			return nil, err
		}
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // Never returns an error.
	err = h.q.SetPassphrase(ctx, db.SetPassphraseParams{
		OwnerID: h.ownerID, PassphraseSalt: salt, PassphraseHash: hashPassphrase(r.New, salt),
	})
	h.lockAll()
	h.bus.directory()
	return &tuttiv1.SetPassphraseResponse{}, err
}

func (h *Hub) lockAll() {
	h.locks.mu.Lock()
	defer h.locks.mu.Unlock()
	h.locks.tokens = map[string]time.Time{}
}

// Unlock implements the API.
func (h *Hub) Unlock(ctx context.Context, r *tuttiv1.UnlockRequest) (*tuttiv1.UnlockResponse, error) {
	s, err := h.q.GetSettings(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if s.PassphraseHash == nil {
		return nil, precondition("set a passphrase first")
	}
	if err := h.checkPassphrase(s, r.Passphrase); err != nil {
		return nil, err
	}
	options, err := readOptions(s)
	if err != nil {
		return nil, err
	}
	return &tuttiv1.UnlockResponse{Token: h.locks.open(autoLock(options))}, nil
}

// open creates a token.
func (l *locks) open(valid time.Duration) string {
	token := rand.Text()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tokens == nil {
		l.tokens = map[string]time.Time{}
	}
	l.tokens[token] = time.Now().Add(valid)
	return token
}

// Lock implements the API. It locks all the devices.
func (h *Hub) Lock(context.Context, *tuttiv1.LockRequest) (*tuttiv1.LockResponse, error) {
	h.lockAll()
	h.bus.directory()
	return &tuttiv1.LockResponse{}, nil
}

// readOptions ignores an option that a newer version wrote.
func readOptions(s db.Setting) (*tuttiv1.Settings, error) {
	out := &tuttiv1.Settings{}
	err := protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(s.Options, out)
	if n := out.Notifications; n != nil {
		for _, w := range n.Words { // From before the rules.
			n.WordRules = append(n.WordRules, &tuttiv1.WordRule{Words: []string{w}})
		}
		n.Words = nil
	}
	return out, err
}

func (h *Hub) options(ctx context.Context) (*tuttiv1.Settings, error) {
	s, err := h.settingsRow(ctx)
	if err != nil {
		return nil, err
	}
	return readOptions(s)
}

// neverLocks is the auto-lock time of hidden chats that stay open.
const neverLocks = -1

// autoLock is the time without a request that ends an unlock.
func autoLock(s *tuttiv1.Settings) time.Duration {
	switch s.AutoLockMinutes {
	case neverLocks:
		return math.MaxInt64
	case 0: // The client locks when the user leaves. This is for a client that cannot.
		return time.Hour
	}
	return time.Duration(s.AutoLockMinutes) * time.Minute
}

// unknownChoice returns the name of an enum field with a number that is not
// in the contract, or an empty string.
func unknownChoice(s *tuttiv1.Settings) (name string) {
	s.ProtoReflect().Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() != protoreflect.EnumKind {
			return true
		}
		values := []protoreflect.EnumNumber{}
		if f.IsList() {
			for i := range v.List().Len() {
				values = append(values, v.List().Get(i).Enum())
			}
		} else {
			values = append(values, v.Enum())
		}
		for _, n := range values {
			if f.Enum().Values().ByNumber(n) == nil {
				name = string(f.Name())
			}
		}
		return name == ""
	})
	return name
}

// GetSettings implements the API.
func (h *Hub) GetSettings(ctx context.Context, _ *tuttiv1.GetSettingsRequest) (*tuttiv1.GetSettingsResponse, error) {
	s, err := h.q.GetSettings(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	options, err := readOptions(s)
	if err != nil {
		return nil, err
	}
	unlocked, err := h.unlocked(ctx)
	if err != nil {
		return nil, err
	}
	top, err := h.topEmoji(ctx)
	res := &tuttiv1.GetSettingsResponse{
		Settings: options, HasPassphrase: s.PassphraseHash != nil, Unlocked: unlocked, LocalTranslation: h.translator != "",
		CanTranscribe: h.transcriber != nil, HasGifs: h.gifs != nil, TopEmoji: top,
	}
	if s.PassphraseSetAt != nil {
		res.PassphraseSetAt = timestamppb.New(*s.PassphraseSetAt)
	}
	return res, err
}

// topEmoji returns the emoji that the user reacts with most.
func (h *Hub) topEmoji(ctx context.Context) (string, error) {
	top, err := h.q.GetTopEmoji(ctx, h.ownerID)
	return append(top, "👍")[0], err
}

// UpdateSettings implements the API.
func (h *Hub) UpdateSettings(ctx context.Context, r *tuttiv1.UpdateSettingsRequest) (*tuttiv1.UpdateSettingsResponse, error) {
	s := r.Settings
	if s == nil || s.AutoLockMinutes < neverLocks || s.AutoLockMinutes > 60 {
		return nil, invalid("the auto-lock time must be -1 to 60 minutes")
	}
	if name := unknownChoice(s); name != "" {
		return nil, invalid("unknown value for %s", name)
	}
	if len(s.Shortcuts) > 200 {
		return nil, invalid("there are too many shortcuts")
	}
	for action, keys := range s.Shortcuts {
		if action == "" || len(action) > 64 || len(keys) > 32 {
			return nil, invalid("a shortcut has a name or keys that are too long")
		}
	}
	if err := checkSettings(s); err != nil {
		return nil, err
	}
	row, err := h.q.GetSettings(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	before, err := readOptions(row)
	if err != nil {
		return nil, err
	}
	if row.PassphraseHash != nil && !sameLock(before, s) {
		// The person at the screen is possibly not the user.
		if ok, err := h.unlocked(ctx); err != nil {
			return nil, err
		} else if !ok {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("unlock the hidden chats before you change their options or the lock"))
		}
	}
	options, err := protojson.Marshal(s)
	if err != nil {
		return nil, err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := h.keepVersion(ctx, q); err != nil {
			return err
		}
		return q.UpdateSettings(ctx, db.UpdateSettingsParams{OwnerID: h.ownerID, Options: options})
	})
	if err != nil {
		return nil, err
	}
	h.useSettings(ctx, before, s)
	if !sameKeepDays(before, s) {
		err = h.deleteOld(ctx)
	}
	return &tuttiv1.UpdateSettingsResponse{}, err
}

// useSettings starts the work that depends on the options, after a change.
func (h *Hub) useSettings(ctx context.Context, before, now *tuttiv1.Settings) {
	h.bus.directory()
	h.photosWanted()
	h.timersChanged()
	if networksChanged(before, now) {
		h.changePeriod(ctx, before, now)
		h.bus.account()
	}
}

// sameKeepDays is true when the rules for the old messages are equal.
func sameKeepDays(a, b *tuttiv1.Settings) bool {
	days := func(s *tuttiv1.Settings) map[string]int32 {
		out := map[string]int32{"": s.KeepDays}
		for id, rule := range s.NetworkRules {
			if rule.KeepDays != nil {
				out[id] = *rule.KeepDays
			}
		}
		return out
	}
	return maps.Equal(days(a), days(b))
}

// lockOptions are the lock and the options of the hidden chats.
var lockOptions = []protoreflect.Name{
	"auto_lock_minutes", "lock_minutes", "lock_on_leave", "lock_passphrase_only", "hidden_apart", "hidden_forward", "hidden_silent",
	"hidden_not_in_search", "assistant_reads_hidden", "hidden_camera_roll", "hidden_name_only",
}

// sameLock is true when these options are equal.
func sameLock(a, b *tuttiv1.Settings) bool {
	fields := a.ProtoReflect().Descriptor().Fields()
	return !slices.ContainsFunc(lockOptions, func(name protoreflect.Name) bool {
		f := fields.ByName(name)
		return !a.ProtoReflect().Get(f).Equal(b.ProtoReflect().Get(f))
	})
}

// SetTimeZone implements the API.
func (h *Hub) SetTimeZone(ctx context.Context, r *tuttiv1.SetTimeZoneRequest) (*tuttiv1.SetTimeZoneResponse, error) {
	if _, err := time.LoadLocation(r.TimeZone); err != nil || r.TimeZone == "" || r.TimeZone == "Local" {
		return nil, invalid("unknown time zone %q", r.TimeZone)
	}
	err := h.q.SetTimeZone(ctx, db.SetTimeZoneParams{OwnerID: h.ownerID, TimeZone: r.TimeZone})
	h.bus.directory()
	wake(h.spaceWake)
	return &tuttiv1.SetTimeZoneResponse{}, err
}

// chatIDs returns the IDs that a change of a chat applies to. A chat with the
// same people on two networks has many teams.
func (h *Hub) chatIDs(ctx context.Context, personID, teamID string) ([]string, error) {
	ids := []string{personID}
	if teamID != "" {
		dir, err := h.openTeams(ctx)
		if err != nil {
			return nil, err
		}
		if ids = dir.chatOf(teamID); ids == nil {
			return nil, found(pgx.ErrNoRows, "team")
		}
	} else if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: personID}); err != nil {
		return nil, found(err, "person")
	}
	return ids, h.guard(ctx, ids...)
}

// changeChat runs fn for each ID of a chat, in one transaction.
func (h *Hub) changeChat(ctx context.Context, personID, teamID string, fn func(q *db.Queries, id string) error) error {
	ids, err := h.chatIDs(ctx, personID, teamID)
	if err != nil {
		return err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		for _, id := range ids {
			if err := fn(q, id); err != nil {
				return err
			}
		}
		return nil
	})
	h.bus.directory()
	return err
}

// SetChatFlags implements the API.
func (h *Hub) SetChatFlags(ctx context.Context, r *tuttiv1.SetChatFlagsRequest) (*tuttiv1.SetChatFlagsResponse, error) {
	if r.Flags == nil {
		return nil, invalid("the flags are missing")
	}
	if r.Flags.Hidden {
		s, err := h.q.GetSettings(ctx, h.ownerID)
		if err != nil {
			return nil, err
		}
		if s.PassphraseHash == nil {
			return nil, precondition("set a passphrase before you hide a chat")
		}
	}
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	err = h.changeChat(ctx, r.GetPersonId(), r.GetTeamId(), func(q *db.Queries, id string) error {
		if err := h.setPinned(ctx, q, space, id, r.Flags.Pinned); err != nil {
			return err
		}
		return q.SetChatFlags(ctx, db.SetChatFlagsParams{
			OwnerID: h.ownerID, ChatID: id, Archived: r.Flags.Archived, Hidden: r.Flags.Hidden, Muted: r.Flags.Muted,
		})
	})
	return &tuttiv1.SetChatFlagsResponse{}, err
}
