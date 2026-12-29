// Command mailserver is a simulated mail server, to try the email connector
// without a real account. Each receiver answers each mail.
package main

import (
	"context"
	"encoding/json"
	"log"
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
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
		"address": address, "password": password, "imap": s.IMAP, "smtp": s.SMTP,
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	<-ctx.Done()
	stop()
	s.Close()
}
