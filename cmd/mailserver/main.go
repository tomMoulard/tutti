// Command mailserver is a simulated mail server, to try the email connector
// without a real account. Each receiver answers each mail.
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

	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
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
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
		"address": address, "password": password, "imap": s.IMAP, "smtp": s.SMTP, "google": "http://" + page.Addr().String(),
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	<-ctx.Done()
	stop()
	s.Close()
}
