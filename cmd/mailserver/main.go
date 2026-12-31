// Command mailserver is a simulated mail server, to try the email connector
// without a real account. Each receiver answers each mail. It also starts a
// simulated Zulip, a simulated IRC server, and a simulated Bluesky.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/tomMoulard/tutti/internal/connector/bluesky/blueskytest"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
	"github.com/tomMoulard/tutti/internal/connector/irc/irctest"
	"github.com/tomMoulard/tutti/internal/connector/zulip/zuliptest"
)

func main() {
	const password = "simulated"
	address := "me@example.com"
	if len(os.Args) > 1 {
		address = os.Args[1]
	}
	s, err := mailtest.Start(address, password)
	if err != nil {
		log.Fatal(err)
	}
	s.Reply = true
	if err := s.Receive("Sam Rivera <sam@example.com>", "Lunch", "Are you free on Friday?", ""); err != nil {
		log.Fatal(err)
	}
	page, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		log.Fatal(err)
	}
	go func() { _ = http.Serve(page, s.Google()) }() //nolint:gosec // A test needs no time limit.
	z, err := zuliptest.Start(address, password)
	if err != nil {
		log.Fatal(err)
	}
	z.Reply = true
	z.Say(zuliptest.Alice, "Did you see the new release?")
	z.SayIn(zuliptest.Bob, "release 2", "Who writes the notes?")
	z.SayIn(zuliptest.Alice, "release 2", "I do.")
	i, err := irctest.Start(irctest.Options{Modern: true, History: true, SASL: true, Password: password, Reply: true})
	if err != nil {
		log.Fatal(err)
	}
	b, err := blueskytest.Start()
	if err != nil {
		log.Fatal(err)
	}
	b.Reply = true
	b.Say(b.Direct(blueskytest.Alice), blueskytest.Alice, "Did you read my last post?", nil)
	b.Say(b.Group("Climbing", blueskytest.Alice, blueskytest.Bob), blueskytest.Bob, "Who has a rope?", nil)
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
		"address": address, "password": password, "imap": s.IMAP, "smtp": s.SMTP, "google": "http://" + page.Addr().String(), "zulip": z.URL, "irc": i.Addr,
		"bluesky": b.URL, "blueskyHandle": blueskytest.Handle, "blueskyPassword": blueskytest.Password,
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	<-ctx.Done()
	stop()
	s.Close()
	z.Close()
	i.Close()
	b.Close()
}
