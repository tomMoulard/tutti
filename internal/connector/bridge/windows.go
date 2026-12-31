package bridge

import "github.com/tomMoulard/tutti/internal/connector"

// googleLogin are the websites that one login at Google visits.
var googleLogin = []string{"google.com", "accounts.youtube.com", "accounts.google.*"}

// googleAsks is the beginning of the hosts of the login itself.
var googleAsks = []string{"accounts."}

// googleSession are the cookies that Google can change during a session.
var googleSession = []string{
	"SIDCC", "__Secure-1PSID", "__Secure-3PSID", "__Secure-1PAPISID", "__Secure-3PAPISID",
	"__Secure-1PSIDTS", "__Secure-3PSIDTS", "__Secure-1PSIDCC", "__Secure-3PSIDCC", "__Secure-OSID",
}

// windows are the login pages of the networks. The start addresses and the
// cookies come from the libraries of the programs in bridges/.
var windows = map[string]*connector.Window{
	"linkedin": {
		Name:  "LinkedIn",
		Start: "https://www.linkedin.com/login", Site: "https://www.linkedin.com/", Domains: []string{"linkedin.com"},
		Needed: []string{"li_at", "JSESSIONID"},
		// LinkedIn ends a session that continues with a part of its cookies.
		Optional: []string{
			"bcookie", "bscookie", "lidc", "liap", "li_rm", "li_gc", "li_mc", "li_theme", "li_theme_set", "lang", "timezone",
			"dfpfpt", "fptctx2", "UserMatchHistory", "AnalyticsSyncHistory", "__cf_bm",
		},
		Unfinished: []string{"/login", "/uas/", "/checkpoint/"}, Field: "request",
	},
	"instagram": {
		Name:  "Instagram",
		Start: "https://www.instagram.com/accounts/login/", Site: "https://www.instagram.com/", Domains: []string{"instagram.com", "facebook.com"},
		Needed: []string{"sessionid", "csrftoken", "ds_user_id"}, Optional: []string{"mid", "ig_did"},
		Unfinished: []string{"/accounts/login", "/challenge/", "/auth_platform/"}, Field: "request",
	},
	"messenger": {
		Name:  "Messenger",
		Start: "https://www.facebook.com/", Site: "https://www.facebook.com/", Domains: []string{"facebook.com"},
		Needed:     []string{"c_user", "xs", "datr"},
		Unfinished: []string{"/login", "/checkpoint/", "/two_step_verification/", "/two_factor/"}, Field: "request",
	},
	"x": {
		Name:  "X",
		Start: "https://x.com/i/flow/login", Site: "https://x.com/", Domains: []string{"x.com", "twitter.com"},
		Needed:     []string{"auth_token", "ct0", "twid"},
		Unfinished: []string{"/i/flow/", "/account/access"}, Field: "request",
	},
	"sms": {
		Name:  "Google",
		Start: "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config",
		Site:  "https://messages.google.com/web/config", Domains: googleLogin,
		Needed: []string{"SID", "HSID", "SSID", "OSID", "APISID", "SAPISID"}, Optional: googleSession,
		Unfinished: googleAsks, Field: "request",
	},
	"gvoice": {
		Name:  "Google Voice",
		Start: "https://voice.google.com/signup", Site: "https://voice.google.com/", Domains: googleLogin,
		Needed: []string{"SID", "HSID", "SSID", "APISID", "SAPISID"}, Optional: append([]string{"OSID"}, googleSession...),
		Unfinished: googleAsks, Field: "request",
	},
	"googlechat": {
		Name:  "Google Chat",
		Start: "https://chat.google.com/", Site: "https://chat.google.com/", Domains: googleLogin,
		Needed: []string{"SID", "HSID", "SSID", "OSID", "COMPASS"}, Optional: append([]string{"APISID", "SAPISID"}, googleSession...),
		Unfinished: googleAsks, Field: "request",
	},
}
