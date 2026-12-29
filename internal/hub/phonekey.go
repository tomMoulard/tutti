package hub

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"slices"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/tomMoulard/tutti/internal/store/db"
)

// The Android app shows the page in a window that has no passkeys. Its key is
// in the secure chip of the phone, which signs only after a face, a finger, or
// the PIN. The table of the passkeys holds the public part.

type phoneKey struct {
	Phone []byte `json:"phone_key,omitempty"` // The public key, as PKIX.
	Name  string `json:"name,omitempty"`      // Its name on the phone.
}

type phoneQuestion struct {
	// Keys are the names of the keys that the phone can use. A new key always
	// has a new name, so an old key works until the hub accepts the new one.
	Keys []string `json:"keys"`
	// Text is what the phone signs.
	Text string `json:"text"`
}

type phoneAnswer struct {
	PublicKey []byte `json:"publicKey"`
	Signature []byte `json:"signature"`
}

// askPhone returns a question that has one answer only. The purpose is in the
// text, so the answer to one question never answers a different one.
func (h *Hub) askPhone(purpose string, keys []string) (session, options string, err error) {
	q := phoneQuestion{Keys: keys, Text: "Tutti " + purpose + " " + rand.Text()}
	text, err := json.Marshal(q)
	return h.passkeys.add(&webauthn.SessionData{Challenge: q.Text, UserID: []byte(keys[0])}, true), string(text), err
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
func newPhoneKey(name, text, answer string) ([]byte, error) {
	var a phoneAnswer
	if err := json.Unmarshal([]byte(answer), &a); err != nil || !signed(a.PublicKey, text, a.Signature) {
		return nil, invalid("the answer of the phone is not valid")
	}
	return json.Marshal(phoneKey{a.PublicKey, name})
}

// signerOf returns the key that signed the text, or nil.
func signerOf(rows []db.Passkey, text, answer string) *db.Passkey {
	var a phoneAnswer
	if json.Unmarshal([]byte(answer), &a) != nil {
		return nil
	}
	for _, r := range rows {
		if k := phoneOf(r); k.Phone != nil && signed(k.Phone, text, a.Signature) {
			return &r
		}
	}
	return nil
}

// phoneOf returns the key of a phone. It is empty for a passkey of a browser.
func phoneOf(r db.Passkey) phoneKey {
	var k phoneKey
	if json.Unmarshal(r.Credential, &k) != nil {
		return phoneKey{}
	}
	return k
}

// phoneKeys returns the names of the keys of all the phones, the last one first.
func phoneKeys(rows []db.Passkey) []string {
	var names []string
	for _, r := range slices.Backward(rows) {
		if k := phoneOf(r); k.Phone != nil {
			names = append(names, k.Name)
		}
	}
	return names
}
