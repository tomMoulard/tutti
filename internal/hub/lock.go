package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// UnlockHeader carries the token of an unlock.
const UnlockHeader = "Tutti-Unlock"

const (
	minPassphrase  = 6
	maxFailures    = 5
	failurePenalty = 30 * time.Second
)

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
	if wait := time.Until(h.locks.retryAt); wait > 0 {
		return connect.NewError(connect.CodeResourceExhausted, errors.New("too many wrong passphrases, wait 30 seconds"))
	}
	if subtle.ConstantTimeCompare(hashPassphrase(passphrase, s.PassphraseSalt), s.PassphraseHash) != 1 {
		if h.locks.failures++; h.locks.failures >= maxFailures {
			h.locks.failures, h.locks.retryAt = 0, time.Now().Add(failurePenalty)
		}
		return connect.NewError(connect.CodePermissionDenied, errors.New("the passphrase is wrong"))
	}
	h.locks.failures = 0
	return nil
}

func requestToken(ctx context.Context) string {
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
	s, err := h.q.GetSettings(ctx, ownerID)
	if err != nil {
		return false, err
	}
	options, err := readOptions(s)
	return h.locks.valid(token, autoLock(options)), err
}

// chatFlags returns the flags by person ID or team ID.
func (h *Hub) chatFlags(ctx context.Context) (map[string]db.ChatFlag, error) {
	rows, err := h.q.ListChatFlags(ctx, ownerID)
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
	out := map[string]bool{}
	if ok, err := h.unlocked(ctx); err != nil || ok {
		return out, err
	}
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
	return nil
}

// SetPassphrase implements the API.
func (h *Hub) SetPassphrase(ctx context.Context, r *tuttiv1.SetPassphraseRequest) (*tuttiv1.SetPassphraseResponse, error) {
	if len([]rune(r.New)) < minPassphrase {
		return nil, invalid("the passphrase needs %d characters or more", minPassphrase)
	}
	s, err := h.q.GetSettings(ctx, ownerID)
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
		OwnerID: ownerID, PassphraseSalt: salt, PassphraseHash: hashPassphrase(r.New, salt),
	})
	h.lockAll()
	return &tuttiv1.SetPassphraseResponse{}, err
}

func (h *Hub) lockAll() {
	h.locks.mu.Lock()
	defer h.locks.mu.Unlock()
	h.locks.tokens = map[string]time.Time{}
}

// Unlock implements the API.
func (h *Hub) Unlock(ctx context.Context, r *tuttiv1.UnlockRequest) (*tuttiv1.UnlockResponse, error) {
	s, err := h.q.GetSettings(ctx, ownerID)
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
	token := rand.Text()
	h.locks.mu.Lock()
	defer h.locks.mu.Unlock()
	if h.locks.tokens == nil {
		h.locks.tokens = map[string]time.Time{}
	}
	h.locks.tokens[token] = time.Now().Add(autoLock(options))
	return &tuttiv1.UnlockResponse{Token: token}, nil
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
	return out, err
}

func autoLock(s *tuttiv1.Settings) time.Duration {
	return time.Duration(s.AutoLockMinutes) * time.Minute
}

// unknownChoice returns the name of an enum field with a number that is not
// in the contract, or an empty string.
func unknownChoice(s *tuttiv1.Settings) (name string) {
	s.ProtoReflect().Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() == protoreflect.EnumKind && f.Enum().Values().ByNumber(v.Enum()) == nil {
			name = string(f.Name())
		}
		return name == ""
	})
	return name
}

// GetSettings implements the API.
func (h *Hub) GetSettings(ctx context.Context, _ *tuttiv1.GetSettingsRequest) (*tuttiv1.GetSettingsResponse, error) {
	s, err := h.q.GetSettings(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	options, err := readOptions(s)
	if err != nil {
		return nil, err
	}
	unlocked, err := h.unlocked(ctx)
	return &tuttiv1.GetSettingsResponse{
		Settings: options, HasPassphrase: s.PassphraseHash != nil, Unlocked: unlocked,
	}, err
}

// UpdateSettings implements the API.
func (h *Hub) UpdateSettings(ctx context.Context, r *tuttiv1.UpdateSettingsRequest) (*tuttiv1.UpdateSettingsResponse, error) {
	s := r.Settings
	if s == nil || s.AutoLockMinutes < 1 || s.AutoLockMinutes > 60 {
		return nil, invalid("the auto-lock time must be 1 to 60 minutes")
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
	options, err := protojson.Marshal(s)
	if err != nil {
		return nil, err
	}
	err = h.q.UpdateSettings(ctx, db.UpdateSettingsParams{OwnerID: ownerID, Options: options})
	h.bus.directory()
	return &tuttiv1.UpdateSettingsResponse{}, err
}

// SetChatFlags implements the API.
func (h *Hub) SetChatFlags(ctx context.Context, r *tuttiv1.SetChatFlagsRequest) (*tuttiv1.SetChatFlagsResponse, error) {
	if r.Flags == nil {
		return nil, invalid("the flags are missing")
	}
	ids := []string{r.GetPersonId()}
	if id := r.GetTeamId(); id != "" {
		dir, err := h.loadTeams(ctx)
		if err != nil {
			return nil, err
		}
		if ids = dir.chatOf(id); ids == nil {
			return nil, found(pgx.ErrNoRows, "team")
		}
	} else if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: ownerID, ID: ids[0]}); err != nil {
		return nil, found(err, "person")
	}
	if err := h.guard(ctx, ids...); err != nil {
		return nil, err
	}
	if r.Flags.Hidden {
		s, err := h.q.GetSettings(ctx, ownerID)
		if err != nil {
			return nil, err
		}
		if s.PassphraseHash == nil {
			return nil, precondition("set a passphrase before you hide a chat")
		}
	}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		for _, id := range ids {
			err := q.SetChatFlags(ctx, db.SetChatFlagsParams{
				OwnerID: ownerID, ChatID: id, Pinned: r.Flags.Pinned, Archived: r.Flags.Archived, Hidden: r.Flags.Hidden,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	h.bus.directory()
	return &tuttiv1.SetChatFlagsResponse{}, err
}
