package cluster

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func startReadinessNode(t *testing.T, edit func(*core.RaftConfig)) *Manager {
	t.Helper()
	db := newTestDB(t)
	cfg := newTestRaftConfig()
	edit(&cfg)
	m, err := NewManager(core.NecropolisConfig{Raft: cfg}, db, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = m.Stop(context.Background())
		_ = db.Close()
	})
	return m
}

func TestReadinessLeaderBecomesReady(t *testing.T) {
	m := startReadinessNode(t, func(c *core.RaftConfig) { c.Bootstrap = true })
	deadline := time.Now().Add(15 * time.Second)
	for m.ReadinessProblem() != "" {
		if time.Now().After(deadline) {
			t.Fatalf("still not ready: %s", m.ReadinessProblem())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Regression: a node whose join was refused answered /ready with 200 while it
// refused every login with 503.
func TestReadinessFailsWhileWaitingToJoin(t *testing.T) {
	m := startReadinessNode(t, func(c *core.RaftConfig) { c.Join = []string{"127.0.0.1:1"} })
	if got := m.ReadinessProblem(); got != "waiting to join the cluster" {
		t.Fatalf("readiness problem %q", got)
	}
}
