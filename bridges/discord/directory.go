package main

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/tomMoulard/tutti/internal/connector"
)

// directory is what Discord told about the people, the chats, and the servers.
type directory struct {
	me string

	mu        sync.Mutex
	people    map[string]user
	channels  map[string]channel
	guilds    map[string]guild
	roles     map[string]string // The name of each role.
	mine      map[string]bool   // The roles of the owner.
	settings  map[string]guildSettings
	relations map[string]int
	lastRead  map[string]string // The last message that the owner read in each chat.
}

func newDirectory(me string) *directory {
	return &directory{
		me: me, people: map[string]user{}, channels: map[string]channel{}, guilds: map[string]guild{}, roles: map[string]string{}, mine: map[string]bool{},
		settings: map[string]guildSettings{}, relations: map[string]int{}, lastRead: map[string]string{},
	}
}

// learn takes the description of the account at the start of a connection.
func (d *directory) learn(r ready) {
	d.meet(r.Users...)
	for _, c := range r.Private {
		d.keep(c)
	}
	for _, g := range r.Guilds {
		d.keepGuild(g)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	clear(d.mine)
	for _, members := range r.MergedMembers {
		for _, m := range members {
			for _, role := range m.Roles {
				d.mine[role] = d.mine[role] || m.UserID == d.me
			}
		}
	}
	for _, s := range r.Settings.Entries {
		d.settings[s.GuildID] = s
	}
	clear(d.relations)
	for _, x := range r.Relationships {
		d.relations[x.ID] = x.Type
	}
	for _, x := range r.ReadState.Entries {
		if x.Type == 0 {
			d.lastRead[x.ID] = string(x.Last)
		}
	}
}

func (d *directory) meet(all ...user) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, u := range all {
		if u.ID != "" {
			d.people[u.ID] = u
		}
	}
}

// keep stores a channel, and returns it with its people. An event does not always
// have them.
func (d *directory) keep(c channel) channel {
	d.meet(c.Recipients...)
	for _, u := range c.Recipients {
		c.RecipientIDs = append(c.RecipientIDs, u.ID)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(c.RecipientIDs) == 0 {
		c.RecipientIDs = d.channels[c.ID].RecipientIDs
	}
	slices.Sort(c.RecipientIDs)
	c.RecipientIDs = slices.Compact(c.RecipientIDs)
	d.channels[c.ID] = c
	return c
}

func (d *directory) keepGuild(g guild) {
	if g.Properties.Name != "" {
		g.guildInfo = g.Properties
	}
	for _, c := range slices.Concat(g.Channels, g.Threads) {
		c.GuildID = g.ID
		d.keep(c)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range g.Roles {
		d.roles[r.ID] = r.Name
	}
	g.MemberCount = cmp.Or(g.MemberCount, d.guilds[g.ID].MemberCount)
	g.Channels, g.Threads, g.Roles = nil, nil, nil
	d.guilds[g.ID] = g
}

// change edits the people of a group. For an unknown group, find asks Discord.
func (d *directory) change(chat string, edit func(people []string) []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.channels[chat]; ok {
		c.RecipientIDs = edit(slices.Clone(c.RecipientIDs))
		d.channels[chat] = c
	}
}

func (d *directory) keepSettings(s guildSettings) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.settings[s.GuildID] = s
}

func (d *directory) relate(id string, kind int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.relations[id] = kind
}

func (d *directory) relation(id string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.relations[id]
}

// blocked returns the people that the owner blocked.
func (d *directory) blocked() []connector.Contact {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []connector.Contact
	for id, kind := range d.relations {
		if kind == blockedPerson {
			out = append(out, d.contact(id))
		}
	}
	return out
}

func (d *directory) markRead(chat, id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastRead[chat] = id
}

func (d *directory) isRead(chat, id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return orderOf(id) <= orderOf(d.lastRead[chat])
}

func (d *directory) channel(id string) (channel, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.channels[id]
	return c, ok
}

func (d *directory) guild(id string) guild {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.guilds[id]
}

func (d *directory) person(id string) (user, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u, ok := d.people[id]
	return u, ok
}

// named returns the ID of the person with this user name.
func (d *directory) named(name string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, u := range d.people {
		if strings.EqualFold(u.Username, name) {
			return id
		}
	}
	return ""
}

// directWith returns the direct chat with a person.
func (d *directory) directWith(id string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for chat, c := range d.channels {
		if c.Type == directChat && slices.Equal(c.RecipientIDs, []string{id}) {
			return chat
		}
	}
	return ""
}

// contact describes a person. The caller has the lock.
func (d *directory) contact(id string) connector.Contact {
	return connector.Contact{Address: id, Name: d.people[id].name()}
}

// sender returns nil for the owner.
func (d *directory) sender(id string) *connector.Contact {
	if id == d.me {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.contact(id)
	return &c
}

// conversation describes a chat for the hub. Discord does not give the people of
// a server.
func (d *directory) conversation(c channel) connector.Conversation {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := connector.Conversation{ID: c.ID}
	if c.GuildID != "" {
		out.Title = d.title(c)
		return out
	}
	var names []string
	for _, id := range c.RecipientIDs {
		if id != d.me {
			out.Members = append(out.Members, d.contact(id))
			names = append(names, d.people[id].name())
		}
	}
	if c.Type == directChat && len(out.Members) == 1 {
		out.Peer, out.Members = &out.Members[0], nil
		return out
	}
	out.Title = cmp.Or(c.Name, strings.Join(names, ", "), "Discord group")
	return out
}

// title returns the name of a channel with the name of its server. A thread also
// has the name of its channel.
func (d *directory) title(c channel) string {
	names := []string{"#" + c.Name}
	if parent := d.channels[c.ParentID]; isThread(c) {
		names = []string{c.Name, "#" + parent.Name}
	}
	return strings.Join(append(names, d.guilds[c.GuildID].Name), ", ")
}

func isThread(c channel) bool { return c.Type >= 10 && c.Type <= 12 }

// largeGuild is the number of members from which only the mentions notify, as
// long as the owner does not choose.
const largeGuild = 2500

// level returns which messages of a channel of a server notify the owner in the
// app of Discord. A muted channel notifies only about a mention.
func (d *directory) level(c channel) level {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, chosen := d.settings[c.GuildID]
	muted, out := s.active(), inherited
	for id := c.ID; id != ""; id = d.channels[id].ParentID {
		for _, x := range s.Channels {
			if x.ID != id {
				continue
			}
			muted = muted || x.active()
			if out == inherited {
				out = x.Level
			}
		}
	}
	if out == inherited && chosen {
		out = s.Level
	}
	if g := d.guilds[c.GuildID]; out == inherited {
		if out = g.Notifications; g.MemberCount > largeGuild {
			out = onlyMentions
		}
	}
	if muted {
		out = max(out, onlyMentions)
	}
	return out
}

// names tells if a message mentions the owner, as the settings of the server
// permit it.
func (d *directory) names(m message, guildID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.settings[guildID]
	return slices.ContainsFunc(m.Mentions, func(u user) bool { return u.ID == d.me }) ||
		m.MentionEveryone && !s.SuppressEveryone ||
		!s.SuppressRoles && slices.ContainsFunc(m.MentionRoles, func(role string) bool { return d.mine[role] })
}

// shows tells if Tutti shows a message. A server can have thousands of messages
// each day, so Tutti takes those that Discord itself tells the owner about.
func (d *directory) shows(m message, c channel) bool {
	if c.GuildID == "" {
		return !c.IsSpam
	}
	switch d.level(c) {
	case allMessages:
		return true
	case noMessages:
		return false
	}
	return m.Author.ID != d.me && d.names(m, c.GuildID)
}
