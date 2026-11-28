package main

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A host agent's samples travel the real path: recorder -> storage ->
// heartbeat checker, which reads the sample state back and judges it.
func TestAgentSamplesAreJudgedAgainstThresholds(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	var woken []string
	rec := &heartbeatRecorder{store: db, nodeID: "solo", now: clock, wake: func(id string) { woken = append(woken, id) }}
	checker := probe.NewHeartbeatChecker(heartbeatSource{store: db})
	checker.SetClock(clock)

	soul := &core.Soul{ID: "host-1", WorkspaceID: "default", Type: core.CheckHeartbeat,
		Weight: core.Duration{Duration: 15 * time.Second},
		Agent: &core.AgentConfig{
			Disk: core.AgentThreshold{Warn: 80, Crit: 95, For: core.Duration{Duration: time.Minute}},
		}}
	ctx := context.Background()
	push := func(used uint64) *core.Judgment {
		t.Helper()
		now = now.Add(15 * time.Second)
		sample := core.AgentSample{Hostname: "web-01", Disks: []core.AgentDisk{{Mount: "/var", Used: used, Total: 100}}}
		if err := rec.RecordAgentSample(ctx, soul, sample, "203.0.113.9"); err != nil {
			t.Fatal(err)
		}
		j, err := checker.Judge(ctx, soul)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}

	if j := push(50); j.Status != core.SoulAlive {
		t.Fatalf("healthy: %s %q", j.Status, j.Message)
	}
	if len(woken) != 1 || woken[0] != "host-1" {
		t.Fatalf("a sample must wake the owner like a ping: %v", woken)
	}
	// 96% starts a breach; it only counts once held for a full minute.
	if j := push(96); j.Status != core.SoulAlive {
		t.Fatalf("first breach sample must not page: %s %q", j.Status, j.Message)
	}
	push(96)
	push(96)
	push(96)
	j := push(96)
	if j.Status != core.SoulDead || !strings.Contains(j.Message, "disk /var at 96.0% (crit at 95%)") {
		t.Fatalf("a minute above crit: %s %q", j.Status, j.Message)
	}
	if j := push(10); j.Status != core.SoulAlive {
		t.Fatalf("recovered: %s %q", j.Status, j.Message)
	}

	// The record is the replicated one: any node reads it back identically.
	st, err := heartbeatSource{store: db}.GetAgentState(ctx, "default", "host-1")
	if err != nil || st == nil || st.Sample.Hostname != "web-01" || len(st.Breach) != 0 {
		t.Fatalf("stored state = %+v, %v", st, err)
	}
	hb, _ := rec.GetHeartbeatState(ctx, "default", "host-1")
	if hb == nil || hb.Pings != 7 {
		t.Fatalf("every sample is a ping: %+v", hb)
	}
}
