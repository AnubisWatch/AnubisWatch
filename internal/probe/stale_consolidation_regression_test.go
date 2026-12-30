package probe

import (
	"context"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testStaleConsolidationSource struct {
	entered, release chan struct{}
	publish          bool
}

func (g *testStaleConsolidationSource) Consolidate(*core.Soul, *core.Judgment) bool {
	close(g.entered)
	<-g.release
	return g.publish
}

func TestStaleConsolidation(t *testing.T) {
	run := func(mode string) int {
		checker := &auditStatusChecker{status: core.SoulAlive}
		registry := NewCheckerRegistry()
		registry.Register(checker)
		store := &recordingProbeStorage{souls: map[string]*core.Soul{}}
		e := NewEngine(EngineOptions{Registry: registry, Store: store, Logger: newTestProbeLogger()})
		defer e.Stop()
		gate := &testStaleConsolidationSource{entered: make(chan struct{}), release: make(chan struct{}), publish: mode != "vote"}
		e.SetConsolidator(gate)
		soul := &core.Soul{ID: "s", Type: checker.Type()}
		runner := &soulRunner{soul: soul, lastStatus: core.SoulUnknown}
		e.souls[soul.ID] = runner
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan struct{})
		go func() { defer close(done); e.judgeSoul(ctx, runner) }()
		<-gate.entered
		switch mode {
		case "cancel":
			cancel()
		case "update":
			next := *soul
			next.Name = "replacement"
			runner.setSoul(&next)
		}
		close(gate.release)
		<-done
		return store.judgmentCount()
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"active", 1},
		{"cancel", 0},
		{"update", 0},
		{"vote", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
