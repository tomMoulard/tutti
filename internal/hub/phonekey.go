package hub

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/tomMoulard/tutti/internal/store/db"
)

// The Android app shows the page in a window that has no passkeys. Its key is
// in the secure chip of the phone, which signs only after a face, a finger, or
// the PIN. The table of the passkeys holds the public part.

type phoneKey struct {
	Phone []byte `json:"phone_key,omitempty"` // The public key, as PKIX.
}

type phoneQuestion struct {
	// Key is the name of the key on the phone, one for each user.
	Key string `json:"key"`
	// Text is what the phone signs.
	Text string `json:"text"`
}

type phoneAnswer struct {
	PublicKey []byte `json:"publicKey"`
	Signature []byte `json:"signature"`
}

// askPhone returns a question that has one answer only. The purpose is in the
// text, so the answer to one question never answers a different one.
func (h *Hub) askPhone(purpose string) (session, options string, err error) {
	q := phoneQuestion{Key: "tutti-" + h.ownerID, Text: "Tutti " + purpose + " " + rand.Text()}
	text, err := json.Marshal(q)
	return h.passkeys.add(&webauthn.SessionData{Challenge: q.Text}, true), string(text), err
}

func signed(public []byte, text string, signature []byte) bool {
	key, err := x509.ParsePKIXPublicKey(public)
	if err != nil {
		return false
	}
	k, ok := key.(*ecdsa.PublicKey)
	sum := sha256.Sum256([]byte(text))
	return ok && ecdsa.VerifyASN1(k, sum[:], signature)
}

// newPhoneKey returns what the hub stores of a new key.
func newPhoneKey(text, answer string) ([]byte, error) {
	var a phoneAnswer
	if err := json.Unmarshal([]byte(answer), &a); err != nil || !signed(a.PublicKey, text, a.Signature) {
		return nil, invalid("the answer of the phone is not valid")
	}
	return json.Marshal(phoneKey{a.PublicKey})
}

// phoneOpens tells if one of the keys signed the text.
func phoneOpens(rows []db.Passkey, text, answer string) bool {
	var a phoneAnswer
	if json.Unmarshal([]byte(answer), &a) != nil {
		return false
	}
	for _, r := range rows {
		if k := phoneOf(r); k != nil && signed(k, text, a.Signature) {
			return true
		}
	}
	return false
}

// phoneOf returns the key of a phone, or nil for a passkey of a browser.
func phoneOf(r db.Passkey) []byte {
	var k phoneKey
	if json.Unmarshal(r.Credential, &k) != nil {
		return nil
	}
	return k.Phone
}
