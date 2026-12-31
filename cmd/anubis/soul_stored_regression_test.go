package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// With the server stopped, `souls import --replace` deleted every monitor
// before it looked at the file, gave monitors new IDs, which detached their
// history, and stored ones that cannot run.
func TestStoredSoulsFollowServerRules(t *testing.T) {
	ctx := t.Context()
	setup := func(t *testing.T) (*storage.CobaltDB, func(subcmd, file string, args ...string) error) {
		t.Helper()
		db := newAlertKeyDB(t)
		for _, soul := range []*core.Soul{
			{ID: "a", Name: "A", Type: core.CheckHTTP, Target: "https://a.example", WorkspaceID: "default", Enabled: true, CreatedAt: time.Unix(1000, 0)},
			{ID: "b", Name: "B", Type: core.CheckHTTP, Target: "https://b.example", WorkspaceID: "default", Enabled: true},
			{ID: "j", Name: "Job", Type: core.CheckHeartbeat, WorkspaceID: "default", Enabled: true, Heartbeat: &core.HeartbeatConfig{Token: strings.Repeat("t", 32)}},
			{ID: "x", Name: "A", Type: core.CheckHTTP, Target: "https://x.example", WorkspaceID: "other", Enabled: true},
		} {
			if err := db.SaveSoul(ctx, soul); err != nil {
				t.Fatal(err)
			}
		}
		return db, func(subcmd, file string, args ...string) error {
			path := filepath.Join(t.TempDir(), "souls.json")
			if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
				t.Fatal(err)
			}
			return storedSoulsCommand(ctx, db, subcmd, append(args, path))
		}
	}
	ids := func(t *testing.T, db *storage.CobaltDB) string {
		t.Helper()
		souls, err := db.ListSouls(ctx, "default", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, soul := range souls {
			ids = append(ids, soul.ID)
		}
		return strings.Join(ids, " ")
	}
	const a = `{"name":"A","type":"http","target":"https://new.example"}`
	const job = `{"name":"Job","type":"heartbeat","weight":"1h"}`

	for name, bad := range map[string]string{
		"no target": `{"id":"c","name":"C","type":"http"}`,
		"bad ID":    `{"id":"c/d","name":"C","type":"http","target":"https://c.example"}`,
	} {
		t.Run("failed replace: "+name, func(t *testing.T) {
			db, run := setup(t)
			if err := run("import", "["+a+","+bad+"]", "--replace"); err == nil {
				t.Error("no error")
			}
			if got := ids(t, db); got != "a b j" {
				t.Errorf("monitors left: %s", got)
			}
		})
	}
	t.Run("replace", func(t *testing.T) {
		db, run := setup(t)
		if err := run("import", "["+a+","+job+"]", "--config", "anubis.json", "--replace"); err != nil {
			t.Fatal(err)
		}
		if got := ids(t, db); got != "a j" {
			t.Fatalf("monitors: %s", got)
		}
		soul, _ := db.GetSoulNoCtx("a")
		if soul.Target != "https://new.example" || !soul.Enabled || !soul.CreatedAt.Equal(time.Unix(1000, 0)) {
			t.Errorf("updated soul: %+v", soul)
		}
		if soul, _ = db.GetSoulNoCtx("j"); soul.Heartbeat.Token != strings.Repeat("t", 32) {
			t.Error("the job's ping address changed")
		}
		if soul, err := db.GetSoulNoCtx("x"); err != nil || soul.Target != "https://x.example" {
			t.Errorf("another workspace's monitor changed: %+v, %v", soul, err)
		}
	})
	t.Run("add", func(t *testing.T) {
		db, run := setup(t)
		for range 2 {
			if err := run("add", "["+a+`,{"id":"c","name":"C","type":"http","target":"https://c.example"},{"id":"x","workspace_id":"other","name":"A","type":"http","target":"https://y.example"}]`); err != nil {
				t.Fatal(err)
			}
			if got := ids(t, db); got != "a b c j" {
				t.Fatalf("monitors: %s", got)
			}
		}
		if soul, _ := db.GetSoulNoCtx("c"); !soul.Enabled {
			t.Error("a new monitor without \"enabled\" is never checked")
		}
		if soul, _ := db.GetSoulNoCtx("x"); soul.WorkspaceID != "other" || soul.Target != "https://x.example" {
			t.Errorf("existing soul: %+v", soul)
		}
	})
	t.Run("remove", func(t *testing.T) {
		db, run := setup(t)
		if err := run("add", `[{"id":"b2","name":"B2","type":"http","target":"https://b.example"}]`); err != nil {
			t.Fatal(err)
		}
		soul, _ := db.GetSoulNoCtx("b2")
		soul.Name = "B"
		if err := db.SaveSoul(ctx, soul); err != nil {
			t.Fatal(err)
		}
		if err := storedSoulsCommand(ctx, db, "remove", []string{"B"}); err == nil || ids(t, db) != "a b b2 j" {
			t.Errorf("ambiguous name: %v, left %s", err, ids(t, db))
		}
		if err := storedSoulsCommand(ctx, db, "remove", []string{"b2"}); err != nil || ids(t, db) != "a b j" {
			t.Errorf("by ID: %v, left %s", err, ids(t, db))
		}
	})
}
