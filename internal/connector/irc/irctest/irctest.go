// Package irctest is a small IRC server in memory, for tests and for a try
// without a real account.
package irctest

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

// Options select the functions of a server. The zero value is an old server.
type Options struct {
	// Modern gives each message a time and an ID, and repeats the messages of
	// the user.
	Modern bool
	// History keeps the messages. It needs Modern.
	History bool
	// Password is the one of the accounts "sam" and "other". NickServ checks it
	// when SASL is false.
	Password string
	SASL     bool
	// Reply makes the person "alice" answer each direct message.
	Reply bool
	// OldServices makes NickServ look at the present nickname only.
	OldServices bool
}

// message is a message that the server keeps.
type message struct {
	id, from, target, text string
	at                     time.Time
}

// Server is a server where "alice" and "bob" are always there.
type Server struct {
	Addr     string
	options  Options
	listener net.Listener

	mu       sync.Mutex
	n        int
	clients  []*client
	received []string
	kept     []message
	refuse   map[string]string
	silent   map[string]bool
	taken    string
}

// client is a connection.
type client struct {
	conn net.Conn
	nick string
	caps map[string]bool
	in   []string // The channels.
	out  sync.Mutex
	ok   bool
}

// Start starts a server on a free port of this computer.
func Start(o Options) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		return nil, err
	}
	s := &Server{Addr: l.Addr().String(), options: o, listener: l, refuse: map[string]string{}, silent: map[string]bool{}}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(&client{conn: conn, caps: map[string]bool{}})
		}
	}()
	return s, nil
}

// Close stops the server.
func (s *Server) Close() {
	_ = s.listener.Close()
	s.Drop()
}

// Drop closes the connections, and the server continues.
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.clients {
		_ = c.conn.Close()
	}
}

// Refuse makes the server answer a command, a message to a target, or the entry
// in a channel with this line. An empty line ends it.
func (s *Server) Refuse(what, answer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refuse[what] = answer; answer == "" {
		delete(s.refuse, what)
	}
}

// Silence makes the server ignore a command, or a message with this text.
func (s *Server) Silence(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.silent[what] = true
}

// Take gives a nickname to a person of the server. An empty one makes it free.
func (s *Server) Take(nick string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taken = nick
}

// Received returns the lines that the clients sent.
func (s *Server) Received() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.received)
}

// Say sends a message to a channel or a person.
func (s *Server) Say(from, target, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.say(nil, from, target, text)
}

// Keep puts an old message in the history only.
func (s *Server) Keep(from, target, text string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.kept = append(s.kept, message{fmt.Sprintf("id%d", s.n), from, target, text, at})
}

// Raw sends a line to all the clients.
func (s *Server) Raw(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.clients {
		c.send(text)
	}
}

func (c *client) send(lines ...string) {
	c.out.Lock()
	defer c.out.Unlock()
	_, _ = c.conn.Write([]byte(strings.Join(lines, "\r\n") + "\r\n"))
}

func mask(nick string) string { return nick + "!~" + nick + "@host.example" }

func (m message) line(c *client, batch string) string {
	var tags []string
	if batch != "" {
		tags = append(tags, "batch="+batch)
	}
	if c.caps["server-time"] {
		tags = append(tags, "time="+m.at.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	if c.caps["message-tags"] {
		tags = append(tags, "msgid="+m.id)
	}
	text := ":" + mask(m.from) + " PRIVMSG " + m.target + " :" + m.text
	if len(tags) > 0 {
		text = "@" + strings.Join(tags, ";") + " " + text
	}
	return text
}

// say gives a message to the clients. from is nil for "alice" and "bob". The
// caller holds the lock.
func (s *Server) say(from *client, nick, target, text string) {
	s.n++
	m := message{fmt.Sprintf("id%d", s.n), nick, target, text, time.Now().Truncate(time.Millisecond)}
	if s.options.History {
		s.kept = append(s.kept, m)
	}
	for _, c := range s.clients {
		mine := strings.EqualFold(target, c.nick) || slices.Contains(c.in, strings.ToLower(target))
		if c == from {
			mine = c.caps["echo-message"]
		}
		if mine {
			c.send(m.line(c, ""))
		}
	}
}

func (s *Server) serve(c *client) {
	defer c.conn.Close() //nolint:errcheck // The client is gone.
	s.mu.Lock()
	s.clients = append(s.clients, c)
	s.mu.Unlock()
	in := bufio.NewScanner(c.conn)
	for in.Scan() {
		s.mu.Lock()
		s.received = append(s.received, in.Text())
		s.handle(c, in.Text())
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.clients = slices.DeleteFunc(s.clients, func(x *client) bool { return x == c })
	s.mu.Unlock()
}

// handle answers one line. The caller holds the lock.
func (s *Server) handle(c *client, text string) {
	head, last, long := strings.Cut(text, " :")
	args := strings.Fields(head)
	if long {
		args = append(args, last)
	}
	if len(args) == 0 {
		return
	}
	args = append(args, "", "", "", "")
	command := args[0]
	if s.silent[command] || (command == "PRIVMSG" && s.silent[args[2]]) {
		return
	}
	answer, refused := s.refuse[command]
	if command == "PRIVMSG" && !refused {
		answer, refused = s.refuse[args[1]]
	}
	if refused {
		c.send(answer)
		return
	}
	switch command {
	case "CAP":
		s.capabilities(c, args)
	case "AUTHENTICATE":
		if args[1] == "PLAIN" {
			c.send("AUTHENTICATE +")
			return
		}
		data, _ := base64.StdEncoding.DecodeString(args[1])
		if string(data) == "sam\x00sam\x00"+s.options.Password {
			c.send(":irc.example 900 sam sam sam :You are now logged in as sam", ":irc.example 903 sam :SASL authentication successful")
		} else {
			c.send(":irc.example 904 sam :SASL authentication failed")
		}
	case "NICK":
		if strings.EqualFold(args[1], s.taken) || slices.ContainsFunc(s.clients, func(x *client) bool { return x != c && strings.EqualFold(x.nick, args[1]) }) {
			c.send(":irc.example 433 * " + args[1] + " :Nickname is already in use")
			return
		}
		if c.ok {
			c.send(":" + mask(c.nick) + " NICK " + args[1])
		}
		c.nick = args[1]
		s.welcome(c)
	case "USER":
		c.caps["user"] = true
		s.welcome(c)
	case "NICKSERV":
		account, password := c.nick, args[2]
		if args[3] != "" && !s.options.OldServices {
			account, password = args[2], args[3]
		}
		text := "Invalid password for \x02" + account + "\x02."
		if account = strings.ToLower(account); account != "sam" && account != "other" {
			text = "\x02" + account + "\x02 is not a registered nickname."
		} else if password == s.options.Password {
			text = "You are now identified for \x02" + account + "\x02."
		}
		c.send(":NickServ!NickServ@services. NOTICE " + c.nick + " :" + text)
	case "PING":
		c.send(":irc.example PONG irc.example :" + args[1])
	case "JOIN":
		for name := range strings.SplitSeq(args[1], ",") {
			if answer, refused := s.refuse[name]; refused {
				c.send(answer)
				continue
			}
			c.in = append(c.in, strings.ToLower(name))
			people := c.nick + " @alice +bob"
			if name == "#help" { // Tutti shows two groups with the same people as one chat.
				people += " carol"
			}
			c.send(
				":"+mask(c.nick)+" JOIN "+name, ":irc.example 353 "+c.nick+" = "+name+" :"+people,
				":irc.example 366 "+c.nick+" "+name+" :End of /NAMES list.",
			)
		}
	case "PRIVMSG":
		s.say(c, c.nick, args[1], args[2])
		if s.options.Reply && !strings.HasPrefix(args[1], "#") {
			s.say(nil, args[1], c.nick, "You said: "+args[2])
		}
	case "CHATHISTORY":
		s.history(c, args)
	case "QUIT": // The nickname is free before the client sees the end.
		s.clients = slices.DeleteFunc(s.clients, func(x *client) bool { return x == c })
		_ = c.conn.Close()
	}
}

func (s *Server) capabilities(c *client, args []string) {
	var all []string
	if s.options.Modern {
		all = append(all, "message-tags", "server-time", "echo-message", "batch")
	}
	if s.options.History {
		all = append(all, "draft/chathistory")
	}
	if s.options.SASL {
		all = append(all, "sasl=PLAIN,EXTERNAL")
	}
	switch args[1] {
	case "LS":
		c.caps["cap"] = true
		c.send(":irc.example CAP * LS * :away-notify", ":irc.example CAP * LS :"+strings.Join(all, " "))
	case "REQ":
		for name := range strings.FieldsSeq(args[2]) {
			c.caps[name] = true
		}
		c.send(":irc.example CAP * ACK :" + args[2])
	case "END":
		c.caps["cap"] = false
		s.welcome(c)
	}
}

func (s *Server) welcome(c *client) {
	if c.ok || c.nick == "" || !c.caps["user"] || c.caps["cap"] {
		return
	}
	c.ok = true
	c.send(
		":irc.example 001 "+c.nick+" :Welcome", ":irc.example 005 "+c.nick+" CHATHISTORY=50 MSGREFTYPES=timestamp,msgid :are supported by this server",
		":irc.example 422 "+c.nick+" :MOTD File is missing",
	)
}

func (s *Server) history(c *client, args []string) {
	s.n++
	ref := fmt.Sprintf("b%d", s.n)
	if args[1] == "TARGETS" {
		c.send(":irc.example BATCH +" + ref + " draft/chathistory-targets")
		var seen []string
		for _, m := range s.kept {
			name := m.target
			if strings.EqualFold(name, c.nick) {
				name = m.from
			}
			if !slices.Contains(seen, name) {
				seen = append(seen, name)
				c.send("@batch=" + ref + " :irc.example CHATHISTORY TARGETS " + name + " " + m.at.UTC().Format("2006-01-02T15:04:05.000Z"))
			}
		}
		c.send(":irc.example BATCH -" + ref)
		return
	}
	var page []message
	for _, m := range s.kept {
		if m.id == strings.TrimPrefix(args[3], "msgid=") || "timestamp="+m.at.UTC().Format("2006-01-02T15:04:05.000Z") == args[3] {
			break
		}
		if strings.EqualFold(m.target, args[2]) || (strings.EqualFold(m.from, args[2]) && strings.EqualFold(m.target, c.nick)) {
			page = append(page, m)
		}
	}
	var limit int
	_, _ = fmt.Sscan(args[4], &limit)
	page = page[max(0, len(page)-limit):]
	c.send(":irc.example BATCH +" + ref + " chathistory " + args[2])
	for _, m := range page {
		c.send(m.line(c, ref))
	}
	c.send(":irc.example BATCH -" + ref)
}
