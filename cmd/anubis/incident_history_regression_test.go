package main

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A start loaded only the incidents still open. The resolved ones stayed on
// disk, but the incident list and the SLA report's incident count and mean
// time to resolve lost all of them with every restart and upgrade.
func TestResolvedIncidentsSurviveARestart(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC()
	resolved := now.Add(-time.Hour)
	for _, inc := range []*core.Incident{
		{ID: "open", SoulID: "s", RuleID: "r", WorkspaceID: "default", Status: core.IncidentOpen, StartedAt: now},
		{ID: "resolved", SoulID: "s", RuleID: "r", WorkspaceID: "default", Status: core.IncidentResolved, StartedAt: resolved.Add(-time.Hour), ResolvedAt: &resolved},
	} {
		if err := store.SaveIncident(inc); err != nil {
			t.Fatal(err)
		}
	}

	start := func(t *testing.T) *alert.Manager {
		t.Helper()
		m := alert.NewManager(&alertStorageAdapter{store: store}, logger)
		if err := m.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Stop() })
		return m
	}
	check := func(t *testing.T, m *alert.Manager) {
		t.Helper()
		got := map[string]core.IncidentStatus{}
		for _, inc := range m.ListIncidents() {
			got[inc.ID] = inc.Status
		}
		if got["open"] != core.IncidentOpen {
			t.Errorf("control: the open incident is missing: %v", got)
		}
		if got["resolved"] != core.IncidentResolved {
			t.Errorf("the resolved incident is missing: %v", got)
		}
		if active := m.ListActiveIncidents(); len(active) != 1 || active[0].ID != "open" {
			t.Errorf("active incidents = %v, want only the open one", active)
		}
		if n := m.GetStats().ActiveIncidents; n != 1 {
			t.Errorf("anubis_active_incidents = %d, want 1", n)
		}
	}
	t.Run("start", func(t *testing.T) { check(t, start(t)) })
	t.Run("resync after a snapshot", func(t *testing.T) {
		m := start(t)
		m.Resync()
		check(t, m)
	})
}
