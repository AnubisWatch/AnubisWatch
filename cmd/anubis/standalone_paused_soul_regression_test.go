package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A standalone server scheduled every stored and configured monitor at start,
// so a paused one was checked, and alerted on, again after each restart.
func TestStandaloneStartLeavesPausedSoulsPaused(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	soul := func(id string, enabled bool) core.Soul {
		return core.Soul{ID: id, WorkspaceID: "default", Name: id, Type: core.CheckTCP, Target: "127.0.0.1:1",
			TCP: &core.TCPConfig{}, Enabled: enabled, Weight: core.Duration{Duration: time.Hour}}
	}
	for id, enabled := range map[string]bool{"stored-on": true, "stored-paused": false, "shadowed": true} {
		s := soul(id, enabled)
		if err := db.SaveSoul(ctx, &s); err != nil {
			t.Fatal(err)
		}
	}
	// The config file's definition wins over a stored soul with the same ID.
	cfg := &core.Config{Souls: []core.Soul{soul("config-on", true), soul("config-off", false), soul("shadowed", false)}}
	engine := probe.NewEngine(probe.EngineOptions{Registry: probe.NewCheckerRegistry(), Logger: logger})
	defer engine.Stop()
	if err := NewServer(&ServerDependencies{Config: cfg, Store: db, ProbeEngine: engine, Logger: logger}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	var active []string
	for _, s := range engine.ListActiveSouls() {
		active = append(active, s.ID)
	}
	slices.Sort(active)
	if want := []string{"config-on", "stored-on"}; !slices.Equal(active, want) {
		t.Errorf("running after start: %v, want %v", active, want)
	}
}
