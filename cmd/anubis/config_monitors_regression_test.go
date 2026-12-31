package main

import (
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Monitors of the config file were checked but shown nowhere, and a journey
// taken out of the file, or switched off there, was still listed as enabled
// and, once removed, went on running.
func TestConfigMonitorsAreStoredAndRemoved(t *testing.T) {
	db := newAlertKeyDB(t)
	ctx := t.Context()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	own := core.Soul{ID: "own", Name: "Own", Type: core.CheckTCP, Target: "a.example:1", WorkspaceID: "default", Enabled: true}
	if err := db.SaveSoul(ctx, &own); err != nil {
		t.Fatal(err)
	}
	orphan := core.JourneyConfig{ID: "config-journey-old", Name: "Old", WorkspaceID: "default", Enabled: true}
	if err := db.SaveJourney(ctx, &orphan); err != nil {
		t.Fatal(err)
	}
	config := func(enabled bool, names ...string) *core.Config {
		cfg := &core.Config{}
		for _, name := range names {
			cfg.Souls = append(cfg.Souls, core.Soul{Name: name, Type: core.CheckTCP, Target: name + ".example:1", Enabled: enabled})
			cfg.Journeys = append(cfg.Journeys, core.JourneyConfig{Name: name, Enabled: enabled, Weight: core.Duration{Duration: time.Minute}})
		}
		assignConfigIDs(cfg)
		return cfg
	}
	listed := func() (souls, journeys []string) {
		t.Helper()
		all, err := db.ListSouls(ctx, "default", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		mark := func(name string, enabled bool) string {
			if !enabled {
				return name + " off"
			}
			return name
		}
		for _, s := range all {
			souls = append(souls, mark(s.Name, s.Enabled))
		}
		stored, err := db.ListJourneys(ctx, "default")
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range stored {
			journeys = append(journeys, mark(j.Name, j.Enabled))
		}
		slices.Sort(souls)
		slices.Sort(journeys)
		return souls, journeys
	}
	for _, step := range []struct {
		name            string
		cfg             *core.Config
		souls, journeys []string
	}{
		{"declared", config(true, "a", "b"), []string{"Own", "a", "b"}, []string{"Old", "a", "b"}},
		{"switched off", config(false, "a", "b"), []string{"Own", "a off", "b off"}, []string{"Old", "a off", "b off"}},
		{"one removed", config(true, "a"), []string{"Own", "a"}, []string{"Old", "a"}},
		// What no record says came from the file is never removed.
		{"file emptied", config(true), []string{"Own"}, []string{"Old"}},
	} {
		storeConfigMonitors(ctx, step.cfg, db, logger)
		if souls, journeys := listed(); !slices.Equal(souls, step.souls) || !slices.Equal(journeys, step.journeys) {
			t.Fatalf("%s:\nEXPECTED %q %q\nACTUAL   %q %q", step.name, step.souls, step.journeys, souls, journeys)
		}
	}

	// A restart without a change writes nothing.
	cfg := config(true, "a")
	storeConfigMonitors(ctx, cfg, db, logger)
	first, err := db.GetSoulNoCtx(cfg.Souls[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	storeConfigMonitors(ctx, cfg, db, logger)
	if again, _ := db.GetSoulNoCtx(cfg.Souls[0].ID); !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Error("an unchanged monitor was written again")
	}

	cfg.Channels = []core.ChannelConfig{{Name: "Ops"}}
	cfg.Verdicts.Rules = []core.AlertRule{{Name: "Down"}, {ID: "named", Name: "Named", WorkspaceID: "other"}}
	items := &restStorageAdapter{configItems: configItems(cfg)}
	want := []string{cfg.Souls[0].ID, cfg.Journeys[0].ID, configEntityID(configChannelIDPrefix, "Ops"), configEntityID(configRuleIDPrefix, "Down")}
	slices.Sort(want)
	if got := items.ConfigFileItems(""); !slices.Equal(got, want) {
		t.Errorf("from the file: %q, want %q", got, want)
	}
	if got := items.ConfigFileItems("other"); !slices.Equal(got, []string{"named"}) {
		t.Errorf("another workspace: %q", got)
	}

	// The file's definition wins, so the API must not accept another.
	rest := &restStorageAdapter{store: db, configOwned: configOwned(cfg)}
	journey := cfg.Journeys[0]
	for name, err := range map[string]error{
		"save monitor":   rest.SaveSoul(ctx, first),
		"delete monitor": rest.DeleteSoul(ctx, first.ID),
		"save journey":   rest.SaveJourneyNoCtx(&journey),
		"delete journey": rest.DeleteJourneyNoCtx(journey.ID),
	} {
		if !errors.Is(err, core.ErrInConfigFile) {
			t.Errorf("%s: EXPECTED a refusal ACTUAL %v", name, err)
		}
	}
	if err := rest.SaveSoul(ctx, &own); err != nil {
		t.Errorf("control: %v", err)
	}
	if err := rest.DeleteJourneyNoCtx("config-journey-old"); err != nil {
		t.Errorf("a journey left over from an older version cannot be deleted: %v", err)
	}
}
