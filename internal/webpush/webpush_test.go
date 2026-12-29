package webpush

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func decode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The browser of the example in RFC 8291, appendix A.
func browser(t *testing.T) Device {
	return Device{
		Key:  decode(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		Auth: decode(t, "BTBZMqHH6r4Tts7J_aSIgg"),
	}
}

func TestEncryptionOfTheStandard(t *testing.T) {
	private, err := ecdh.P256().NewPrivateKey(decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt(browser(t), []byte("When I grow up, I want to be a watermelon"), private, decode(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if encode(got) != want {
		t.Errorf("got %s", encode(got))
	}
	if _, err := encrypt(browser(t), make([]byte, MaxText+1), private, make([]byte, 16)); err == nil {
		t.Error("a text that is too long left")
	}
	if _, err := encrypt(Device{Key: []byte("x")}, nil, private, nil); err == nil {
		t.Error("a wrong key was accepted")
	}
}

func TestCheck(t *testing.T) {
	good := browser(t)
	good.Endpoint = "https://push.example/1"
	if err := good.Check(); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*Device){
		"no address": func(d *Device) { d.Endpoint = "" }, "a file": func(d *Device) { d.Endpoint = "file:///etc/passwd" },
		"a long address": func(d *Device) { d.Endpoint += strings.Repeat("x", 3000) }, "no key": func(d *Device) { d.Key = nil },
		"a short secret": func(d *Device) { d.Auth = d.Auth[1:] },
	} {
		d := good
		if change(&d); d.Check() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSend(t *testing.T) {
	if _, err := New(make([]byte, 32), "", nil); err == nil {
		t.Error("a key of zeros was accepted")
	}
	key := sha256.Sum256([]byte("key"))
	s, err := New(key[:], "https://app.example.com", http.DefaultTransport)
	if err != nil {
		t.Fatal(err)
	}
	code := http.StatusCreated
	var header http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header
		w.WriteHeader(code)
	}))
	defer server.Close()
	d := browser(t)
	d.Endpoint = server.URL + "/abc"
	if err := s.Send(t.Context(), d, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if header.Get("Content-Encoding") != "aes128gcm" || header.Get("Ttl") != "86400" {
		t.Errorf("header = %v", header)
	}
	token, public, _ := strings.Cut(strings.TrimPrefix(header.Get("Authorization"), "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(decode(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(time.Unix(claims.Exp, 0)); claims.Aud != server.URL || claims.Sub != "https://app.example.com" || left <= 0 || left > 24*time.Hour {
		t.Errorf("claims = %+v", claims)
	}
	from, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), decode(t, public))
	if err != nil {
		t.Fatal(err)
	}
	hash, sign := sha256.Sum256([]byte(parts[0]+"."+parts[1])), decode(t, parts[2])
	if !ecdsa.Verify(from, hash[:], new(big.Int).SetBytes(sign[:32]), new(big.Int).SetBytes(sign[32:])) {
		t.Error("the signature is wrong")
	}

	for status, gone := range map[int]bool{http.StatusGone: true, http.StatusNotFound: true, http.StatusTooManyRequests: false, http.StatusFound: false} {
		code = status
		if err := s.Send(t.Context(), d, nil); err == nil || errors.Is(err, ErrGone) != gone {
			t.Errorf("%d: %v", status, err)
		}
	}
	server.Close()
	for _, bad := range []Device{d, {Endpoint: d.Endpoint}, {Endpoint: ":", Key: d.Key, Auth: d.Auth}} {
		if err := s.Send(t.Context(), bad, nil); err == nil {
			t.Errorf("the send to %q worked", bad.Endpoint)
		}
	}
}
