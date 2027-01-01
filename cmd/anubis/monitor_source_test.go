package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// The alert manager holds escalations of paused monitors and journeys.
func TestMonitorSourceKnowsPausedMonitorsAndJourneys(t *testing.T) {
	store, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	for _, enabled := range []bool{true, false} {
		if err := store.SaveSoul(ctx, &core.Soul{ID: "s", Name: "s", WorkspaceID: "team", Type: core.CheckHTTP, Target: "https://example.com", Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveJourney(ctx, &core.JourneyConfig{ID: "j", Name: "j", WorkspaceID: "team", Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		find := monitorSource(store)
		for _, id := range []string{"s", "j"} {
			if got := find("team", id); got == nil || got.ID != id || got.Enabled != enabled {
				t.Errorf("%s enabled=%v: %+v", id, enabled, got)
			}
		}
		if got := find("team", "gone"); got != nil {
			t.Errorf("unknown monitor: %+v", got)
		}
	}
}
