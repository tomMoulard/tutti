package main

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// loose is a value that Discord writes as a string, as a number, or as null.
type loose string

// UnmarshalJSON implements json.Unmarshaler.
func (l *loose) UnmarshalJSON(data []byte) error { //nolint:unparam // The interface has the error.
	if *l = loose(strings.Trim(string(data), `"`)); *l == "null" {
		*l = ""
	}
	return nil
}

// orderOf returns the place of an ID in time. A new ID is always larger.
func orderOf[ID ~string](id ID) uint64 {
	n, _ := strconv.ParseUint(string(id), 10, 64)
	return n
}

// epoch is the start of the time of Discord, in milliseconds.
const epoch = 1420070400000

// timeOf returns the time in an ID.
func timeOf(id string) time.Time {
	return time.UnixMilli(int64(orderOf(id)>>22) + epoch) //nolint:gosec // 42 bits are always positive.
}

// idAt returns an ID with this time.
func idAt(at time.Time) string { return strconv.FormatInt((at.UnixMilli()-epoch)<<22, 10) }

type user struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Avatar     string `json:"avatar"`
}

func (u user) name() string { return cmp.Or(u.GlobalName, u.Username, "Discord user") }

// The types of a channel that are not a part of a server.
const (
	directChat = 1
	groupChat  = 3
)

type channel struct {
	ID            string   `json:"id"`
	Type          int      `json:"type"`
	GuildID       string   `json:"guild_id"`
	ParentID      string   `json:"parent_id"` // The category, or the channel of a thread.
	Name          string   `json:"name"`
	Icon          string   `json:"icon"`
	LastMessageID string   `json:"last_message_id"`
	Recipients    []user   `json:"recipients"`
	RecipientIDs  []string `json:"recipient_ids"`
	IsSpam        bool     `json:"is_spam"`
}

// guildInfo describes a server. Discord calls it a guild.
type guildInfo struct {
	Name          string `json:"name"`
	Icon          string `json:"icon"`
	Notifications level  `json:"default_message_notifications"`
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type guild struct {
	guildInfo

	ID          string    `json:"id"`
	Properties  guildInfo `json:"properties"` // The same, in a complete description.
	MemberCount int       `json:"member_count"`
	Channels    []channel `json:"channels"`
	Threads     []channel `json:"threads"`
	Roles       []named   `json:"roles"`
}

// level tells which messages of a channel notify the owner.
type level int

const (
	allMessages level = iota
	onlyMentions
	noMessages
	inherited
)

type mute struct {
	Muted  bool `json:"muted"`
	Config *struct {
		End *time.Time `json:"end_time"`
	} `json:"mute_config"`
}

func (m mute) active() bool {
	return m.Muted && (m.Config == nil || m.Config.End == nil || time.Now().Before(*m.Config.End))
}

// guildSettings are the notification settings of the owner for a server.
type guildSettings struct {
	mute

	GuildID          string `json:"guild_id"`
	Level            level  `json:"message_notifications"`
	SuppressEveryone bool   `json:"suppress_everyone"`
	SuppressRoles    bool   `json:"suppress_roles"`
	Channels         []struct {
		mute

		ID    string `json:"channel_id"`
		Level level  `json:"message_notifications"`
	} `json:"channel_overrides"`
}

// The type of a relationship with a blocked person.
const blockedPerson = 2

type relationship struct {
	ID   string `json:"id"`
	Type int    `json:"type"`
	User user   `json:"user"` // Only a new relationship has it.
}

type readState struct {
	ID       string `json:"id"`
	Type     int    `json:"read_state_type"` // Zero for a channel.
	Last     loose  `json:"last_message_id"`
	Mentions int    `json:"mention_count"`
}

// ready is the first event of a new connection.
type ready struct {
	Users         []user    `json:"users"`
	Private       []channel `json:"private_channels"`
	Guilds        []guild   `json:"guilds"`
	MergedMembers [][]struct {
		UserID string   `json:"user_id"`
		Roles  []string `json:"roles"`
	} `json:"merged_members"` // In the order of the guilds.
	ReadState struct {
		Entries []readState `json:"entries"`
	} `json:"read_state"`
	Settings struct {
		Entries []guildSettings `json:"entries"`
	} `json:"user_guild_settings"`
	Relationships []relationship `json:"relationships"`
	SessionID     string         `json:"session_id"`
	ResumeURL     string         `json:"resume_gateway_url"`
	Token         string         `json:"auth_token"` // A new token, or empty.
}

// The types of a message that a person wrote, and the start of a call.
const (
	plainMessage  = 0
	callMessage   = 3
	replyMessage  = 19
	slashCommand  = 20
	contextAction = 23
)

const voiceFlag = 1 << 13

type attachment struct {
	Filename string  `json:"filename"`
	Type     string  `json:"content_type"`
	Size     int64   `json:"size"`
	URL      string  `json:"url"`
	Seconds  float64 `json:"duration_secs"`
}

type emoji struct {
	ID   string `json:"id"` // Empty for a usual emoji.
	Name string `json:"name"`
}

func (e emoji) String() string {
	if e.ID != "" {
		return ":" + e.Name + ":"
	}
	return e.Name
}

// content is the part of a message that a forward copies.
type content struct {
	Content     string       `json:"content"`
	Flags       int          `json:"flags"`
	Attachments []attachment `json:"attachments"`
	Stickers    []named      `json:"sticker_items"`
	Embeds      []struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		URL         string `json:"url"`
	} `json:"embeds"`
	Poll *struct {
		Question struct {
			Text string `json:"text"`
		} `json:"question"`
	} `json:"poll"`
}

type message struct {
	content

	ID              string     `json:"id"`
	ChannelID       string     `json:"channel_id"`
	Type            int        `json:"type"`
	Author          user       `json:"author"`
	Nonce           loose      `json:"nonce"`
	EditedAt        *time.Time `json:"edited_timestamp"`
	Mentions        []user     `json:"mentions"`
	MentionRoles    []string   `json:"mention_roles"`
	MentionEveryone bool       `json:"mention_everyone"`
	Reference       struct {
		MessageID string `json:"message_id"`
	} `json:"message_reference"`
	Forwarded []struct {
		Message content `json:"message"`
	} `json:"message_snapshots"`
	Reactions []struct {
		Emoji emoji `json:"emoji"`
		Count int   `json:"count"`
		Me    bool  `json:"me"`
	} `json:"reactions"`
}

// packet is one message of the live connection.
type packet struct {
	Op       int             `json:"op"`
	Data     json.RawMessage `json:"d"`
	Sequence int64           `json:"s"`
	Type     string          `json:"t"`
}
