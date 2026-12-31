package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"time"
)

// SignWebhook returns the signature of a webhook. The time in it lets the program of the
// user refuse a request that somebody sends again later.
func SignWebhook(secret string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.%s", at.Unix(), body) // A hash accepts each write.
	return fmt.Sprintf("t=%d,v1=%x", at.Unix(), mac.Sum(nil))
}
