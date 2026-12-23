package probe

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type transitionForgetRecorder struct {
	mu        sync.Mutex
	forgotten []string
	judgments int
}

func (r *transitionForgetRecorder) ProcessJudgment(*core.Soul, core.SoulStatus, *core.Judgment) {
	r.mu.Lock()
	r.judgments++
	r.mu.Unlock()
}
func (r *transitionForgetRecorder) ForgetSoulTransitionRetries(workspace, soul string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forgotten = append(r.forgotten, workspace+"/"+soul)
}

type delayedRetryRecorder struct {
	mu               sync.Mutex
	entered, release chan struct{}
	pending          bool
	forgets          int
}

func (r *delayedRetryRecorder) ProcessJudgment(*core.Soul, core.SoulStatus, *core.Judgment) {
	close(r.entered)
	<-r.release
	r.mu.Lock()
	r.pending = true
	r.mu.Unlock()
}

func (r *delayedRetryRecorder) ForgetSoulTransitionRetries(_, _ string) {
	r.mu.Lock()
	r.pending = false
	r.forgets++
	r.mu.Unlock()
}

func TestRemovedRunnerClearsRetryProducedByInFlightAlert(t *testing.T) {
	recorder := &delayedRetryRecorder{entered: make(chan struct{}), release: make(chan struct{})}
	registry := NewCheckerRegistry()
	registry.Register(newScheduleFakeChecker(core.SoulDead))
	engine := newTestEngine(t, EngineOptions{Registry: registry, Alerter: recorder})
	engine.UpsertSoul(&core.Soul{ID: "s", WorkspaceID: "w", Enabled: true, Type: scheduleFakeType, Weight: core.Duration{Duration: time.Hour}})
	select {
	case <-recorder.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("alert evaluation did not start")
	}
	engine.RemoveSoul("s")
	close(recorder.release)
	engine.Stop()
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.pending || recorder.forgets < 2 {
		t.Fatalf("pending=%v cleanup calls=%d", recorder.pending, recorder.forgets)
	}
}

func TestRemovedRunnerDoesNotAlertAfterBlockedCallback(t *testing.T) {
	recorder := &transitionForgetRecorder{}
	registry := NewCheckerRegistry()
	registry.Register(newScheduleFakeChecker(core.SoulDead))
	entered, release := make(chan struct{}), make(chan struct{})
	engine := newTestEngine(t, EngineOptions{Registry: registry, Alerter: recorder, OnJudgment: func(*core.Judgment) {
		close(entered)
		<-release
	}})
	engine.UpsertSoul(&core.Soul{ID: "s", WorkspaceID: "w", Enabled: true, Type: scheduleFakeType, Weight: core.Duration{Duration: time.Hour}})
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("judgment callback did not start")
	}
	engine.RemoveSoul("s")
	close(release)
	engine.Stop()
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.judgments != 0 {
		t.Fatalf("removed runner evaluated %d alerts", recorder.judgments)
	}
	if len(recorder.forgotten) < 1 {
		t.Fatal("removed runner did not clear its retry state")
	}
	for _, got := range recorder.forgotten {
		if got != "w/s" {
			t.Fatalf("forgotten = %v", recorder.forgotten)
		}
	}
}

func TestRemovedRunnerCancelsManualCheckBeforeAlert(t *testing.T) {
	recorder := &transitionForgetRecorder{}
	registry := NewCheckerRegistry()
	registry.Register(newScheduleFakeChecker(core.SoulDead))
	entered, release := make(chan struct{}), make(chan struct{})
	engine := newTestEngine(t, EngineOptions{Registry: registry, Alerter: recorder, OnJudgment: func(*core.Judgment) {
		close(entered)
		<-release
	}})
	runnerCtx, cancel := context.WithCancel(context.Background())
	engine.mu.Lock()
	engine.souls["s"] = &soulRunner{soul: &core.Soul{ID: "s", WorkspaceID: "w", Enabled: true, Type: scheduleFakeType}, ctx: runnerCtx, cancel: cancel, ticker: time.NewTicker(time.Hour)}
	engine.mu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := engine.TriggerImmediate(context.Background(), "s"); done <- err }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("manual check callback did not start")
	}
	engine.RemoveSoul("s")
	close(release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("manual check error = %v, want canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manual check did not stop")
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.judgments != 0 {
		t.Fatalf("removed runner evaluated %d alerts", recorder.judgments)
	}
}

func TestRemovedRunnerClearsRetryProducedByInFlightManualAlert(t *testing.T) {
	recorder := &delayedRetryRecorder{entered: make(chan struct{}), release: make(chan struct{})}
	registry := NewCheckerRegistry()
	registry.Register(newScheduleFakeChecker(core.SoulDead))
	engine := newTestEngine(t, EngineOptions{Registry: registry, Alerter: recorder})
	runnerCtx, cancel := context.WithCancel(context.Background())
	engine.mu.Lock()
	engine.souls["s"] = &soulRunner{soul: &core.Soul{ID: "s", WorkspaceID: "w", Enabled: true, Type: scheduleFakeType}, ctx: runnerCtx, cancel: cancel, ticker: time.NewTicker(time.Hour)}
	engine.mu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := engine.TriggerImmediate(context.Background(), "s"); done <- err }()
	select {
	case <-recorder.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("manual alert evaluation did not start")
	}
	engine.RemoveSoul("s")
	close(recorder.release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("manual check error = %v, want canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manual check did not finish")
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.pending || recorder.forgets < 2 {
		t.Fatalf("pending=%v cleanup calls=%d", recorder.pending, recorder.forgets)
	}
}

func TestProbeUnassignmentForgetsVolatileTransitionRetries(t *testing.T) {
	recorder := &transitionForgetRecorder{}
	engine := newTestEngine(t, EngineOptions{Alerter: recorder})
	makeSoul := func(id string) *core.Soul {
		return &core.Soul{ID: id, WorkspaceID: "workspace", Enabled: true, Type: core.CheckType("none"), Weight: core.Duration{Duration: time.Hour}}
	}
	a, b, c := makeSoul("a"), makeSoul("b"), makeSoul("c")
	engine.UpsertSoul(a)
	changed := *a
	changed.Weight = core.Duration{Duration: 2 * time.Hour}
	engine.UpsertSoul(&changed)
	recorder.mu.Lock()
	if len(recorder.forgotten) != 0 {
		recorder.mu.Unlock()
		t.Fatalf("interval update forgot retries: %v", recorder.forgotten)
	}
	recorder.mu.Unlock()
	engine.RemoveSoul("a")
	engine.AssignSouls([]*core.Soul{b, c})
	engine.AssignSouls([]*core.Soul{c})
	moved := *c
	moved.Regions = []string{"another-region"}
	engine.UpsertSoul(&moved)
	engine.RemoveSoul("missing")
	engine.Stop()
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	want := []string{"workspace/a", "workspace/b", "workspace/c"}
	seen := make(map[string]bool)
	for _, got := range recorder.forgotten {
		seen[got] = true
	}
	for _, value := range want {
		if !seen[value] {
			t.Fatalf("forgotten = %v, want %v", recorder.forgotten, want)
		}
		delete(seen, value)
	}
	if len(seen) > 0 {
		t.Fatalf("forgot unrelated souls: %v", seen)
	}
}
