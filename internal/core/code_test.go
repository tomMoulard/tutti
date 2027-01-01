package core

import (
	"strings"
	"testing"
	"time"
)

func TestLoginCode(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]struct {
		code  string
		valid time.Duration
	}{
		"Your code is 482 913. It is valid for 10 minutes. Do not share it.": {"482 913", 10 * time.Minute},
		"Your code:1234": {"1234", 0},
		"G-482913 is your Google verification code.":               {"482913", 0},
		"Votre code de connexion est le 482913, valable 1 heure":   {"482913", time.Hour},
		"Tu código es 48-29-13 (30 segundos)":                      {"48-29-13", 30 * time.Second},
		"Il tuo codice: 9912":                                      {"9912", 0},
		"Ihr Sicherheitscode lautet 482-913. Gültig 5 Min.":        {"482-913", 5 * time.Minute},
		"Code 482913 for your payment of 1200 EUR":                 {"482913", 0},
		"OTP 482913 valid 90 hours":                                {"482913", 24 * time.Hour},
		"Call +33 6 00 00 00 01. Your code is 5566.":               {"5566", 0},
		"Your code is 4829.\nIf it was not you, call 0800 123 456": {"4829", 0},
		"We meet at 1830":                                          {},
		"The code of conduct":                                      {},
		"Your code costs 1200 €":                                   {},
		"The code is on 12.05.2026":                                {},
		"The code is at https://example.com/123456":                {},
		"Use the promo code 482913 today":                          {},
		"Le code postal 75011":                                     {},
		"The gate code for this week is 4021.":                     {},
		"Door code: 4021":                                          {},
		"Le digicode est 4021":                                     {},
		"My postcode is 12345":                                     {},
		"code " + strings.Repeat("x", 100) + " 482913":             {},
		"code 4829 " + strings.Repeat("x", 2000):                   {},
	} {
		if code, valid := LoginCode(text); code != want.code || valid != want.valid {
			t.Errorf("LoginCode(%.60q) = %q, %v, want %q, %v", text, code, valid, want.code, want.valid)
		}
	}
}

func TestCanReply(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		network, address string
		want             bool
	}{
		{"sms", "+33600000001", true},
		{"sms", "38200", true},
		{"sms", "My Bank", false},
		{"imessage", "INFOSMS", false},
		{"imessage", "alice@example.com", true},
		{"slack", "U123", true},
	} {
		if got := CanReply(tt.network, tt.address); got != tt.want {
			t.Errorf("CanReply(%s, %s) = %v", tt.network, tt.address, got)
		}
	}
}

func TestInTime(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tt := range []struct {
		age    time.Duration
		limits []time.Duration
		want   bool
	}{
		{time.Minute, []time.Duration{time.Hour, 2 * time.Minute}, true},
		{5 * time.Minute, []time.Duration{time.Hour, 2 * time.Minute}, false},
		{time.Minute, []time.Duration{time.Hour, 0}, false},
		{0, nil, false},
	} {
		if got := InTime(now.Add(-tt.age), now, tt.limits); got != tt.want {
			t.Errorf("InTime(%v, %v) = %v", tt.age, tt.limits, got)
		}
	}
}
