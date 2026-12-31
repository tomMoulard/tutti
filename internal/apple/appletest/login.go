package appletest

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/apple"
)

// Login is the sign-in page of Apple for one registration.
type Login struct {
	// Login asks this page.
	Login *apple.Login
	// Subject is the ID of the account.
	Subject atomic.Value
	// Change replaces values of the next ID tokens. It is a map[string]any.
	Change atomic.Value

	nonce atomic.Value // Of the last visit.
}

// StartLogin starts the page for one test. Redirect is the page of the hub.
func StartLogin(t *testing.T, redirect string) *Login {
	t.Helper()
	key, file := newKey(t)
	l := &Login{}
	l.Subject.Store("001234.abc")
	l.nonce.Store("")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth", func(_ http.ResponseWriter, r *http.Request) { l.nonce.Store(r.FormValue("nonce")) })
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		answer := map[string]string{}
		switch {
		case !signed(r.FormValue("client_secret"), &key.PublicKey) || !l.isOurs(r.FormValue("client_secret")):
			answer["error"] = "invalid_client"
		case r.FormValue("code") != "right" || r.FormValue("redirect_uri") != redirect:
			answer["error"] = "invalid_grant"
		default:
			answer["id_token"] = l.idToken(r.FormValue("client_id"))
		}
		if answer["error"] != "" {
			w.WriteHeader(http.StatusBadRequest)
		}
		if err := json.NewEncoder(w).Encode(answer); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	var err error
	l.Login, err = apple.NewLogin(apple.Registration{ID: "app.example.login", Team: "TEAM", KeyID: "KEY", Key: file, Redirect: redirect})
	if err != nil {
		t.Fatal(err)
	}
	l.Login.AuthURL, l.Login.TokenURL = server.URL+"/auth", server.URL+"/token"
	return l
}

// isOurs tells if a secret names the registration, and lives now.
func (l *Login) isOurs(secret string) bool {
	var claims struct {
		Team     string `json:"iss"`
		ID       string `json:"sub"`
		Audience string `json:"aud"`
		Ends     int64  `json:"exp"`
	}
	body, err := base64.RawURLEncoding.DecodeString(strings.Split(secret, ".")[1])
	if err != nil || json.Unmarshal(body, &claims) != nil {
		return false
	}
	return claims.Team == "TEAM" && claims.ID == "app.example.login" && claims.Audience == "https://appleid.apple.com" && claims.Ends > time.Now().Unix()
}

func (l *Login) idToken(client string) string {
	claims := map[string]any{
		"iss": "https://appleid.apple.com", "aud": client, "sub": l.Subject.Load(), "nonce": l.nonce.Load(),
		"exp": time.Now().Add(time.Hour).Unix(), "email": "maya@privaterelay.example",
	}
	change, _ := l.Change.Load().(map[string]any)
	maps.Copy(claims, change)
	text, _ := json.Marshal(claims) // A map of simple values has no error.
	return "e30." + base64.RawURLEncoding.EncodeToString(text) + ".sig"
}

// Form is what Apple sends with the browser. It has the name at the first login only.
func Form(state, code, first, last string) url.Values {
	form := url.Values{"state": {state}, "code": {code}}
	if first != "" {
		form.Set("user", `{"name":{"firstName":"`+first+`","lastName":"`+last+`"},"email":"maya@privaterelay.example"}`)
	}
	return form
}
