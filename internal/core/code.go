package core

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	// notLogin are the other things that have the name "code", such as the one of a door.
	notLogin = regexp.MustCompile(`(?i)\b(?:gate|door|building|zip|post(?:al)?|promo(?:tion)?|discount|coupon|voucher|gift|reduction|rabatt|area|country|bar|qr|source|dress|error|tracking)[ -]?codes?\b|\bdigicodes?\b|\bcodes?[ -](?:promo|postal|barre|source)\b`)
	codeWord = regexp.MustCompile(`(?i)\b(?:\p{L}*codes?|c[oó]digo|codice|otp|pin|tan|verification)\b`)
	// aNumber is 4 to 8 digits, maybe in two or three groups.
	aNumber  = regexp.MustCompile(`\b(?:\d{3}[ -]\d{3,4}|\d{2}[ -]\d{2}[ -]\d{2}|\d{4,8})\b`)
	codeTime = regexp.MustCompile(`(?i)\b(\d{1,3}) ?(sec|sek|seg|min|h|std|stunde|ora|ore)\p{L}*`)
	// aSum is the text after a number that is not a code.
	aSum = regexp.MustCompile(`(?i)^ ?(?:[€$£%°]|(?:eur|euros?|usd|gbp|chf|dollars?|pounds?|km|kg|points?)\b)`)
)

const (
	maxCodeText = 2000
	// maxCodeGap is the space between the word and its number, in bytes.
	maxCodeGap = 80
)

// LoginCode finds the code of a login in a text, for example "482 913". valid
// is zero when the text does not tell how long the code works.
func LoginCode(text string) (code string, valid time.Duration) {
	if len(text) > maxCodeText {
		return "", 0
	}
	words := codeWord.FindAllStringIndex(notLogin.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat("_", len(s)) }), -1)
	near := maxCodeGap + 1
	for _, n := range aNumber.FindAllStringIndex(text, -1) {
		if !standsAlone(text[:n[0]], text[n[1]:]) {
			continue
		}
		for _, w := range words {
			// A number before the word is less probable.
			if gap := max(n[0]-w[1], 2*(w[0]-n[1])); gap < near {
				near, code = gap, text[n[0]:n[1]]
			}
		}
	}
	if code == "" {
		return "", 0
	}
	if m := codeTime.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := time.Hour
		switch strings.ToLower(m[2]) {
		case "sec", "sek", "seg":
			unit = time.Second
		case "min":
			unit = time.Minute
		}
		valid = min(time.Duration(n)*unit, 24*time.Hour)
	}
	return code, valid
}

// standsAlone tells if a number is not a part of a longer number, of a date, of
// an address, or of a price.
func standsAlone(before, after string) bool {
	last, size := utf8.DecodeLastRuneInString(before)
	previous, _ := utf8.DecodeLastRuneInString(before[:len(before)-size])
	first, size := utf8.DecodeRuneInString(after)
	next, _ := utf8.DecodeRuneInString(after[size:])
	if strings.ContainsRune("+€$£/@_=", last) || strings.ContainsRune("/@_=", first) || aSum.MatchString(after) {
		return false
	}
	joint := func(r rune) bool { return strings.ContainsRune(" .,:-", r) }
	return (!joint(last) || !unicode.IsDigit(previous)) && (!joint(first) || !unicode.IsDigit(next))
}

// CanReply tells if a person can answer an address. A bank or a shop sends an
// SMS with a name in place of a number.
func CanReply(network, address string) bool {
	return network != "sms" && network != "imessage" || strings.Contains(address, "@") || !strings.ContainsFunc(address, unicode.IsLetter)
}
