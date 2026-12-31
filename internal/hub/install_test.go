package hub_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestServerTellsHowItGetsANewVersion(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	get := func(e *Env) *v1.GetServerResponse {
		t.Helper()
		return Must(e.GetServer(ctx, &v1.GetServerRequest{}))(t)
	}
	s := get(e)
	if age := time.Since(s.StartedAt.AsTime()); age < 0 || age > time.Minute {
		t.Errorf("the server started %v ago", age)
	}
	if s.Image != "" || s.Commands != "" || s.Updates != nil {
		t.Errorf("a server without Docker = %v", s)
	}

	folder := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.Install = hub.Install{Image: "tutti:0.1.12", Commands: "./update.sh", Updates: folder}
	e.Restart()
	if s = get(e); s.Image != "tutti:0.1.12" || s.Commands != "./update.sh" || s.Updates == nil || s.Updates.Running {
		t.Errorf("before the first look = %v", s)
	}

	write("update", "2026-12-02T04:00:00Z 0.1.12\n")
	u := get(e).Updates
	if u.Running || u.Version != "0.1.12" || !u.UpdatedAt.AsTime().Equal(time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("after an update by hand = %v", u)
	}

	write("looked", "")
	if u = get(e).Updates; !u.Running || u.Version != "0.1.12" {
		t.Errorf("after a look by cron = %v", u)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(folder, "looked"), old, old); err != nil {
		t.Fatal(err)
	}
	if u = get(e).Updates; u.Running || u.Version != "0.1.12" {
		t.Errorf("a script that stopped = %v", u)
	}
}

func TestOnlyTheAdministratorGetsTheUpdateCommands(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	e.Install = hub.Install{Image: "tutti:0.1.12", Commands: "./update.sh"}
	e.Restart()
	if _, err := e.Pool.Exec(t.Context(), "INSERT INTO owner (id, name) VALUES ('other', 'Ana')"); err != nil {
		t.Fatal(err)
	}
	s := Must(e.As("other").GetServer(t.Context(), &v1.GetServerRequest{}))(t)
	if s.Commands != "" || s.Image != "tutti:0.1.12" {
		t.Errorf("a different user = %v", s)
	}
}
