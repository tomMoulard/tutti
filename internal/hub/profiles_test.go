package hub_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func settingsOf(t *testing.T, e *Env) *v1.Settings {
	t.Helper()
	return Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
}

func saveProfile(t *testing.T, e *Env, name, space string) string {
	t.Helper()
	return Must(e.SaveProfile(t.Context(), &v1.SaveProfileRequest{Profile: &v1.Profile{Name: name, SpaceId: space}}))(t).Profile.Id
}

func useProfile(t *testing.T, e *Env, id string) {
	t.Helper()
	Must(e.UseProfile(t.Context(), &v1.UseProfileRequest{ProfileId: id}))(t)
}

// profileNow returns the name of the profile that is on.
func profileNow(t *testing.T, e *Env) string {
	t.Helper()
	for _, p := range Must(e.ListProfiles(t.Context(), &v1.ListProfilesRequest{}))(t).Profiles {
		if p.On {
			return p.Name
		}
	}
	return ""
}

func TestProfileOfASpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	work, private := newSpaces(t, e)
	changeSettings(t, e, func(s *v1.Settings) { s.Theme = v1.Theme_THEME_LIGHT })
	saveProfile(t, e, "Work", work.Id)
	expect := func(when, profile string, theme v1.Theme) {
		t.Helper()
		if now, got := profileNow(t, e), settingsOf(t, e).Theme; now != profile || got != theme {
			t.Errorf("%s: %q with %s, want %q with %s", when, now, got, profile, theme)
		}
	}
	expect("before the space opens", "", v1.Theme_THEME_LIGHT)

	openSpace(ctx, t, e, work.Id)
	expect("a new profile has the values of now", "Work", v1.Theme_THEME_LIGHT)
	changeSettings(t, e, func(s *v1.Settings) { s.Theme = v1.Theme_THEME_DARK })
	openSpace(ctx, t, e, private.Id)
	expect("a space without a profile", "", v1.Theme_THEME_LIGHT)
	openSpace(ctx, t, e, work.Id)
	expect("the space again", "Work", v1.Theme_THEME_DARK)

	_, err := e.SaveProfile(ctx, &v1.SaveProfileRequest{Profile: &v1.Profile{Name: "Second", SpaceId: work.Id}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.DeleteSpace(ctx, &v1.DeleteSpaceRequest{SpaceId: work.Id}))(t)
	expect("the space is gone", "", v1.Theme_THEME_LIGHT)
	if p := Must(e.ListProfiles(ctx, &v1.ListProfilesRequest{}))(t).Profiles; len(p) != 1 || p[0].SpaceId != "" {
		t.Errorf("profiles = %v", p)
	}
}

func TestHoursOfASpaceTurnOnItsProfile(t *testing.T) {
	t.Parallel()
	e, ctx, now := Start(t), t.Context(), time.Now()
	work, private := newSpaces(t, e)
	saveProfile(t, e, "Work", work.Id)
	saveProfile(t, e, "Private", private.Id)
	openSpace(ctx, t, e, work.Id)
	work.Hours = everyDay(now.Add(-8*time.Hour), now.Add(-time.Hour))
	saveSpace(ctx, t, e, work)
	openEarlier(t, e)
	e.Eventually("the hours turn on the profile of the next space", func() bool { return profileNow(t, e) == "Private" })
}

func TestProfileByHand(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	work, private := newSpaces(t, e)
	inWork, holidays := saveProfile(t, e, "Work", work.Id), saveProfile(t, e, "Holidays", "")
	_, err := e.UseProfile(ctx, &v1.UseProfileRequest{ProfileId: inWork})
	wantCode(t, err, connect.CodeFailedPrecondition)

	useProfile(t, e, holidays)
	openSpace(ctx, t, e, work.Id)
	if now := profileNow(t, e); now != "Holidays" {
		t.Errorf("the space turned off the profile of the user: %q", now)
	}
	useProfile(t, e, "")
	if now := profileNow(t, e); now != "Work" {
		t.Errorf("after the end of the profile: %q", now)
	}
	Must(e.SaveProfile(ctx, &v1.SaveProfileRequest{Profile: &v1.Profile{Id: inWork, Name: "Office", SpaceId: private.Id}}))(t)
	if now := profileNow(t, e); now != "" {
		t.Errorf("a profile of a closed space is on: %q", now)
	}
	useProfile(t, e, holidays)
	changeSettings(t, e, func(s *v1.Settings) { s.Theme = v1.Theme_THEME_DARK })
	Must(e.DeleteProfile(ctx, &v1.DeleteProfileRequest{ProfileId: holidays}))(t)
	if now, theme := profileNow(t, e), settingsOf(t, e).Theme; now != "" || theme != v1.Theme_THEME_UNSPECIFIED {
		t.Errorf("after the deletion: %q with %s", now, theme)
	}
}

// The opening of a space must never delete a message, open the lock, or let a
// program in.
func TestProfileKeepsWhatIsDangerous(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	work, _ := newSpaces(t, e)
	saveProfile(t, e, "Work", work.Id)
	short := int32(30)
	pause := timestamppb.New(time.Now().Add(time.Hour).Truncate(time.Second))
	changeSettings(t, e, func(s *v1.Settings) {
		s.KeepDays, s.NoApi, s.LockMinutes, s.HiddenNotInSearch = 365, true, 7, true
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {KeepDays: &short, Signature: "Tom"}}
		s.Notifications = &v1.NotificationSettings{PausedUntil: pause}
	})
	Must(e.Hub.OpenSpace(ctx, &v1.OpenSpaceRequest{SpaceId: work.Id}))(t)
	s := Must(e.Hub.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	if s.KeepDays != 365 || !s.NoApi || s.LockMinutes != 7 || !s.HiddenNotInSearch || s.NetworkRules["sms"].GetKeepDays() != 30 {
		t.Errorf("the profile changed %v", s)
	}
	if !s.Notifications.PausedUntil.AsTime().Equal(pause.AsTime()) {
		t.Error("the profile ended the pause of the notifications")
	}
	if s.NetworkRules["sms"].Signature != "" {
		t.Error("the profile has a value from after its start")
	}
}

// A rule that the user removed after the start of the profile must not come back.
func TestProfileBringsNoOldTimeToKeep(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	work, private := newSpaces(t, e)
	month, always := int32(30), true
	keepAMonth := func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {KeepDays: &month, KeepTimed: &always, ImportDays: 365, Signature: "Tom"}}
	}
	keepAll := func(s *v1.Settings) { s.NetworkRules = nil }
	expectAll := func(when string) {
		t.Helper()
		rule := settingsOf(t, e).NetworkRules["sms"]
		if rule.GetSignature() != "Tom" || rule.KeepDays != nil || rule.GetKeepTimed() || rule.GetImportDays() != 0 {
			t.Errorf("%s: the rule is %v", when, rule)
		}
	}
	changeSettings(t, e, keepAMonth)
	saveProfile(t, e, "Work", work.Id)
	changeSettings(t, e, keepAll)
	openSpace(ctx, t, e, work.Id)
	expectAll("the profile is on")

	openSpace(ctx, t, e, private.Id)
	changeSettings(t, e, keepAMonth)
	openSpace(ctx, t, e, work.Id)
	changeSettings(t, e, keepAll)
	openSpace(ctx, t, e, private.Id)
	expectAll("the profile is off")
}

func TestMaximumOfProfiles(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for n := range 20 {
		saveProfile(t, e, fmt.Sprint(n), "")
	}
	_, err := e.SaveProfile(t.Context(), &v1.SaveProfileRequest{Profile: &v1.Profile{Name: "one more"}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestVersionsOfTheSettings(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	versions := func() []*v1.SettingsVersion {
		return Must(e.ListSettingsVersions(ctx, &v1.ListSettingsVersionsRequest{}))(t).Versions
	}
	changeSettings(t, e, func(s *v1.Settings) { s.TextPx = 18 })
	changeSettings(t, e, func(s *v1.Settings) { s.TextPx = 20 })
	if v := versions(); len(v) != 1 || v[0].Settings.TextPx != 0 {
		t.Errorf("two changes in one minute give %v", v)
	}
	Must(e.Pool.Exec(ctx, "UPDATE settings_version SET until = until - interval '2 minutes'"))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.TextPx = 21 })
	if v := versions(); len(v) != 2 || v[0].Settings.TextPx != 20 {
		t.Errorf("the newest version is not first: %v", v)
	}
	Must(e.Pool.Exec(ctx, `INSERT INTO settings_version (id, owner_id, options, until)
		SELECT '0' || n, 'me', '{}', now() - interval '1 day' FROM generate_series(1, 60) n`))(t)
	Must(e.Pool.Exec(ctx, "UPDATE settings_version SET until = until - interval '2 minutes'"))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.TextPx = 22 })
	if n := len(versions()); n != 50 {
		t.Errorf("Tutti keeps %d versions", n)
	}
}

func TestAdvancedMethodsTellADatabaseProblem(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	h := e.Hub
	work, _ := newSpaces(t, e)
	saveProfile(t, e, "Work", work.Id)
	profile, webhook := saveProfile(t, e, "Holidays", ""), saveWebhook(t, e, "https://example.com").Webhook
	Must(e.AddAgent(ctx, &v1.AddAgentRequest{Name: "Agent"}))(t)
	always := func(call func(context.Context) error) func() func(context.Context) error {
		return func() func(context.Context) error { return call }
	}
	inTurn := func(first, second func(context.Context) error) func() func(context.Context) error {
		return func() func(context.Context) error {
			return func(ctx context.Context) error {
				if err := first(ctx); err != nil {
					return err
				}
				return second(ctx)
			}
		}
	}
	openWork := run1(h.OpenSpace, &v1.OpenSpaceRequest{SpaceId: work.Id})
	closeAll := run1(h.OpenSpace, &v1.OpenSpaceRequest{})
	for name, prepare := range map[string]func() func(context.Context) error{
		"ListSettingsVersions": always(run1(h.ListSettingsVersions, &v1.ListSettingsVersionsRequest{})),
		"ListProfiles":         always(run1(h.ListProfiles, &v1.ListProfilesRequest{})),
		"SaveProfile":          always(run1(h.SaveProfile, &v1.SaveProfileRequest{Profile: &v1.Profile{Id: profile, Name: "Holidays"}})),
		"UseProfile":           inTurn(run1(h.UseProfile, &v1.UseProfileRequest{ProfileId: profile}), run1(h.UseProfile, &v1.UseProfileRequest{})),
		"OpenSpace":            inTurn(openWork, closeAll),
		"DeleteProfile": func() func(context.Context) error {
			id := saveProfile(t, e, "Short", "")
			useProfile(t, e, id)
			return run1(h.DeleteProfile, &v1.DeleteProfileRequest{ProfileId: id})
		},
		"DeleteSpace": func() func(context.Context) error {
			s := saveSpace(ctx, t, e, &v1.Space{Name: "Short"})
			openSpace(ctx, t, e, s.Id)
			return run1(h.DeleteSpace, &v1.DeleteSpaceRequest{SpaceId: s.Id})
		},
		"ListWebhooks": always(run1(h.ListWebhooks, &v1.ListWebhooksRequest{})),
		"SaveWebhook":  always(run1(h.SaveWebhook, &v1.SaveWebhookRequest{Webhook: webhook})),
		"SaveWebhook new": func() func(context.Context) error {
			Must(e.Pool.Exec(ctx, "DELETE FROM webhook WHERE id <> $1", webhook.Id))(t)
			return run1(h.SaveWebhook, &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: "https://example.com/new"}})
		},
		"DeleteWebhook": func() func(context.Context) error {
			return run1(h.DeleteWebhook, &v1.DeleteWebhookRequest{WebhookId: saveWebhook(t, e, "https://example.com/short").Webhook.Id})
		},
		"ListAgents": always(run1(h.ListAgents, &v1.ListAgentsRequest{})),
		"AddAgent":   always(run1(h.AddAgent, &v1.AddAgentRequest{Name: "Agent"})),
		"RemoveAgent": func() func(context.Context) error {
			return run1(h.RemoveAgent, &v1.RemoveAgentRequest{AgentId: Must(e.AddAgent(ctx, &v1.AddAgentRequest{Name: "Short"}))(t).Agent.Id})
		},
	} {
		t.Run(name, func(t *testing.T) { EachFault(t, prepare) })
	}
}
