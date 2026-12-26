package main

import (
	"context"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

func TestMonitorLookup(t *testing.T) {
	store, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.SaveSoul(ctx, &core.Soul{ID: "stored", Name: "stored", WorkspaceID: "team"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJourney(ctx, &core.JourneyConfig{ID: "trip", Name: "trip", WorkspaceID: "team"}); err != nil {
		t.Fatal(err)
	}
	exists := monitorLookup(&core.Config{
		Souls:    []core.Soul{{ID: "from-file"}},
		Journeys: []core.JourneyConfig{{ID: "trip-from-file"}},
	}, store)
	for id, want := range map[string]bool{"stored": true, "trip": true, "from-file": true, "trip-from-file": true, "gone": false} {
		// Records may name their workspace or not.
		for _, workspace := range []string{"team", "default"} {
			if got, err := exists(workspace, id); err != nil || got != want {
				t.Errorf("%s in %s: %v, %v; want %v", id, workspace, got, err, want)
			}
		}
	}
	if err := store.DeleteSoul(ctx, "team", "stored"); err != nil {
		t.Fatal(err)
	}
	if got, err := exists("team", "stored"); err != nil || got {
		t.Errorf("deleted monitor: %v, %v", got, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := exists("team", "gone"); err == nil {
		t.Error("a closed store must not say that a monitor is gone")
	}
}
