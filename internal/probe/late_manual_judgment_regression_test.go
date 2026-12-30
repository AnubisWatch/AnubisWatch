package probe

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testLateManualJudgmentSource struct {
	mockProbeStorage
	entered, release chan struct{}
	saves            int
}

func (*testLateManualJudgmentSource) Type() core.CheckType      { return scheduleFakeType }
func (*testLateManualJudgmentSource) Validate(*core.Soul) error { return nil }
func (s *testLateManualJudgmentSource) Judge(context.Context, *core.Soul) (*core.Judgment, error) {
	close(s.entered)
	<-s.release
	return &core.Judgment{Status: core.SoulAlive}, nil
}
func (s *testLateManualJudgmentSource) SaveJudgment(context.Context, *core.Judgment) error {
	s.saves++
	return nil
}

func TestLateManualJudgment(t *testing.T) {
	run := func(mode string) int {
		fixture := &testLateManualJudgmentSource{entered: make(chan struct{}), release: make(chan struct{})}
		registry := NewCheckerRegistry()
		registry.Register(fixture)
		e := newTestEngine(t, EngineOptions{Registry: registry, Store: fixture})
		owner, stop := context.WithCancel(context.Background())
		defer stop()
		e.souls["s"] = &soulRunner{soul: &core.Soul{ID: "s", Enabled: true, Type: scheduleFakeType}, ctx: owner, cancel: stop, ticker: time.NewTicker(time.Hour)}
		defer e.RemoveSoul("s")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := e.TriggerImmediate(ctx, "s"); done <- err }()
		<-fixture.entered
		switch mode {
		case "remove":
			e.RemoveSoul("s")
		case "cancel":
			cancel()
		case "stop":
			stop()
		}
		close(fixture.release)
		err := <-done
		if (err == nil) != (mode == "active") {
			t.Fatalf("mode %s returned %v", mode, err)
		}
		return fixture.saves
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"active", 1},
		{"remove", 0},
		{"stop", 0},
		{"cancel", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
