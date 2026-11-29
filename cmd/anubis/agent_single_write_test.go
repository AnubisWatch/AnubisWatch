package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// batchReplicator commits like the Raft FSM: a batch is unpacked and applied in
// order, and the top-level commands are recorded so a test can count log entries.
type batchReplicator struct {
	store   *storage.CobaltDB
	entries []core.FSMCommand
}

func (r *batchReplicator) ApplyMutation(cmd core.FSMCommand, _ time.Duration) (uint64, uint64, error) {
	r.entries = append(r.entries, cmd)
	if cmd.Op != core.FSMBatch {
		return 1, 1, r.store.ApplyFSMCommand(&cmd)
	}
	var subs []core.FSMCommand
	if err := json.Unmarshal(cmd.Value, &subs); err != nil {
		return 0, 0, err
	}
	for i := range subs {
		if err := r.store.ApplyFSMCommand(&subs[i]); err != nil {
			return 0, 0, err
		}
	}
	return 1, 1, nil
}

// One agent sample is one Raft log entry, not one per record.
func TestAgentSampleIsOneReplicatedWrite(t *testing.T) {
	db := newAlertKeyDB(t)
	rep := &batchReplicator{store: db}
	var woken []string
	rec := &heartbeatRecorder{
		store: db, nodeID: "n1", rest: &restStorageAdapter{store: db, replicator: rep},
		now:  func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		wake: func(id string) { woken = append(woken, id) },
	}
	soul := &core.Soul{ID: "host-1", WorkspaceID: "default", Type: core.CheckHeartbeat, Agent: &core.AgentConfig{}}
	ctx := context.Background()

	sample := core.AgentSample{Hostname: "web-01", CPUPercent: 12}
	if err := rec.RecordAgentSample(ctx, soul, sample, "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if len(rep.entries) != 1 || rep.entries[0].Op != core.FSMBatch {
		t.Fatalf("one sample must be one batch log entry, got %d entries: %+v", len(rep.entries), rep.entries)
	}
	var subs []core.FSMCommand
	if err := json.Unmarshal(rep.entries[0].Value, &subs); err != nil || len(subs) != 2 {
		t.Fatalf("batch = %+v (%v)", subs, err)
	}
	if subs[0].Key != core.AgentStateKey("default", "host-1") || subs[1].Key != core.HeartbeatStateKey("default", "host-1") {
		t.Fatalf("the sample must come before the ping it belongs to: %q then %q", subs[0].Key, subs[1].Key)
	}
	if len(woken) != 1 || woken[0] != "host-1" {
		t.Fatalf("owner wake = %v", woken)
	}

	// Both records are readable, with the same timestamp.
	as, err := loadAgentState(db, "default", "host-1")
	hb, err2 := loadHeartbeatState(db, "default", "host-1")
	if err != nil || err2 != nil || as == nil || hb == nil {
		t.Fatalf("records missing: %v %v %v %v", as, hb, err, err2)
	}
	if as.Sample.Hostname != "web-01" || hb.Pings != 1 || hb.LastSource != "203.0.113.9" || !as.At.Equal(hb.LastPingAt) {
		t.Fatalf("agent=%+v heartbeat=%+v", as, hb)
	}

	// A plain heartbeat ping stays a single set, and a second sample counts up.
	if err := rec.RecordHeartbeat(ctx, &core.Soul{ID: "cron-1", WorkspaceID: "default", Type: core.CheckHeartbeat}, core.HeartbeatSuccess, "", "x"); err != nil {
		t.Fatal(err)
	}
	if last := rep.entries[len(rep.entries)-1]; last.Op != core.FSMSet || last.Key != core.HeartbeatStateKey("default", "cron-1") {
		t.Fatalf("a plain ping is one set: %+v", last)
	}
	if err := rec.RecordAgentSample(ctx, soul, sample, "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if hb, _ := loadHeartbeatState(db, "default", "host-1"); hb.Pings != 2 {
		t.Fatalf("pings = %d", hb.Pings)
	}
}

// Standalone has no consensus to save, but the same two records are written.
func TestAgentSampleStandaloneWritesBothRecords(t *testing.T) {
	db := newAlertKeyDB(t)
	rec := &heartbeatRecorder{store: db, nodeID: "solo"}
	soul := &core.Soul{ID: "host-1", WorkspaceID: "default", Type: core.CheckHeartbeat, Agent: &core.AgentConfig{}}
	if err := rec.RecordAgentSample(context.Background(), soul, core.AgentSample{Hostname: "h"}, "x"); err != nil {
		t.Fatal(err)
	}
	if as, _ := loadAgentState(db, "default", "host-1"); as == nil || as.Sample.Hostname != "h" {
		t.Fatalf("agent state = %+v", as)
	}
	if hb, _ := loadHeartbeatState(db, "default", "host-1"); hb == nil || hb.Pings != 1 {
		t.Fatalf("heartbeat state = %+v", hb)
	}
}
