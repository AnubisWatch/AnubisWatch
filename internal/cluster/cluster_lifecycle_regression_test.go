package cluster

import (
	"context"
	"io"
	"log/slog"
	"runtime"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

func TestDistributorUnregisterSoleNodeDoesNotStrandSouls(t *testing.T) {
	d := NewDistributor("node-1", "us-east", StrategyRoundRobin, newTestLogger())
	d.RegisterNode("node-1", "us-east")
	if _, err := d.AssignSoul(&core.Soul{ID: "soul-1", Name: "API"}); err != nil {
		t.Fatal(err)
	}
	d.UnregisterNode("node-1")
	if owner, ok := d.GetNodeForSoul("soul-1"); ok {
		t.Fatalf("soul-1 remained mapped to unregistered node %q", owner)
	}

	d.RegisterNode("node-2", "us-east")
	owner, err := d.AssignSoul(&core.Soul{ID: "soul-1", Name: "API"})
	if err != nil || owner != "node-2" {
		t.Fatalf("AssignSoul after node-2 joined = %q, %v; want node-2, nil", owner, err)
	}
}

func TestManagerStopDoesNotDeadlockApplyObserver(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storage.NewEngine(core.StorageConfig{Path: dir}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := core.NecropolisConfig{
		Enabled: true, SingleNode: true, NodeName: "node-1",
		Raft: core.RaftConfig{
			NodeID:           "node-1",
			BindAddr:         "127.0.0.1:0",
			ElectionTimeout:  core.Duration{Duration: 50 * time.Millisecond},
			HeartbeatTimeout: core.Duration{Duration: 20 * time.Millisecond},
			CommitTimeout:    core.Duration{Duration: 500 * time.Millisecond},
			Bootstrap:        true,
		},
	}

	mgr, err := NewManager(cfg, db, logger)
	if err != nil {
		t.Fatal(err)
	}

	inObserver := make(chan struct{}, 1)
	releaseObserver := make(chan struct{})
	observerDone := make(chan struct{}, 1)
	mgr.SetApplyObserver(func(cmd core.FSMCommand) {
		if cmd.Key == "gate-key" {
			inObserver <- struct{}{}
			<-releaseObserver
			_ = mgr.IsLeader()
			_ = mgr.HasQuorum()
			_ = mgr.LiveMembers()
			observerDone <- struct{}{}
		}
	})

	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !mgr.IsLeader() && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if !mgr.IsLeader() {
		_ = mgr.Stop(context.Background())
		t.Fatal("manager never became leader")
	}

	go func() {
		_, _, _ = mgr.ApplyMutation(core.FSMCommand{Op: core.FSMSet, Key: "gate-key", Value: []byte("v")}, 5*time.Second)
	}()
	<-inObserver

	stopDone := make(chan struct{})
	go func() {
		_ = mgr.Stop(context.Background())
		close(stopDone)
	}()

	gateDeadline := time.Now().Add(2 * time.Second)
	for mgr.Running() {
		if time.Now().After(gateDeadline) {
			close(releaseObserver)
			t.Fatal("Manager.Stop held m.mu while waiting on node.Stop()")
		}
		runtime.Gosched()
	}
	close(releaseObserver)

	select {
	case <-observerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("apply observer deadlocked during Manager.Stop()")
	}
	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Manager.Stop() did not finish after observer returned")
	}
}

func TestBatcherStopRespectsContextDeadline(t *testing.T) {
	var got time.Duration
	b := NewBatcher(func(cmd core.FSMCommand, timeout time.Duration) (uint64, uint64, error) {
		got = timeout
		return 1, 1, nil
	}, time.Hour, newTestLogger())
	b.Enqueue(core.FSMCommand{Op: core.FSMSet, Key: "k", Value: []byte("v")})

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	b.Stop(ctx)

	if got <= 0 || got > 150*time.Millisecond {
		t.Fatalf("final flush apply timeout = %v, want (0, 150ms]", got)
	}
}
