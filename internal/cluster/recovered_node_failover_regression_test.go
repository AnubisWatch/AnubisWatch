package cluster

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testRecoveredNodeFailoverSource struct {
	slog.Handler
	entered, release chan struct{}
}

func (*testRecoveredNodeFailoverSource) Enabled(context.Context, slog.Level) bool { return true }
func (h *testRecoveredNodeFailoverSource) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Node missed its heartbeat and was marked unhealthy" {
		close(h.entered)
		<-h.release
	}
	return nil
}

func TestRecoveredNodeFailover(t *testing.T) {
	run := func(mode string) string {
		d := NewDistributor("a", "east", StrategyRoundRobin, newTestLogger())
		d.RegisterNode("a", "east")
		if _, err := d.AssignSoul(&core.Soul{ID: "s"}); err != nil {
			t.Fatal(err)
		}
		d.RegisterNode("b", "east")
		d.failoverTimeout = time.Hour
		d.nodeLoads["a"].LastHeartbeat = time.Now().Add(-2 * time.Hour)
		gate := &testRecoveredNodeFailoverSource{Handler: slog.DiscardHandler, entered: make(chan struct{}), release: make(chan struct{})}
		d.logger = slog.New(gate)
		done := make(chan struct{})
		go func() { defer close(done); d.failoverStaleNodes() }()
		select {
		case <-gate.entered:
		case <-done:
			t.Fatal("no stale detection")
		}
		switch mode {
		case "heartbeat":
			d.Heartbeat("a")
		case "register":
			d.RegisterNode("a", "east")
		case "other":
			d.Heartbeat("b")
		}
		close(gate.release)
		<-done
		owner, _ := d.GetNodeForSoul("s")
		return owner
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"stale", "b"},
		{"heartbeat", "a"},
		{"register", "a"},
		{"other", "b"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
