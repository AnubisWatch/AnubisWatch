package probe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testManualSaveOwnershipSource struct {
	mockProbeStorage
	entered, release chan struct{}
}

func (s *testManualSaveOwnershipSource) SaveJudgment(context.Context, *core.Judgment) error {
	close(s.entered)
	<-s.release
	return nil
}

func TestManualSaveOwnership(t *testing.T) {
	run := func(mode string) int {
		store := &testManualSaveOwnershipSource{entered: make(chan struct{}), release: make(chan struct{})}
		registry := NewCheckerRegistry()
		registry.Register(newScheduleFakeChecker(core.SoulAlive))
		calls := 0
		e := newTestEngine(t, EngineOptions{Registry: registry, Store: store, OnJudgment: func(*core.Judgment) { calls++ }})
		runnerCtx, stop := context.WithCancel(context.Background())
		defer stop()
		e.souls["s"] = &soulRunner{soul: &core.Soul{ID: "s", Enabled: true, Type: scheduleFakeType}, ctx: runnerCtx, cancel: stop, ticker: time.NewTicker(time.Hour)}
		defer e.RemoveSoul("s")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := e.TriggerImmediate(ctx, "s")
			done <- err
		}()
		<-store.entered
		switch mode {
		case "remove":
			e.RemoveSoul("s")
		case "cancel":
			cancel()
		case "retire":
			stop()
		}
		close(store.release)
		err := <-done
		if mode == "active" && err != nil || mode != "active" && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		return calls
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"active", 1},
		{"remove", 0},
		{"cancel", 0},
		{"retire", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
