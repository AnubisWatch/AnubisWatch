package journey

import (
	"context"
	"errors"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestPreCancelledManualRun(t *testing.T) {
	run := func(n int) bool {
		e := NewExecutor(nil, newTestLogger())
		e.SetRunOnceSaver(func(context.Context, *core.JourneyRun) error { return nil })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if n < 0 {
			cancel()
			<-ctx.Done()
			n = -n
		}
		j := &core.JourneyConfig{ID: "j"}
		for i := 0; i < n; i++ {
			j.Steps = append(j.Steps, core.JourneyStep{Type: "journey-budget-test", Target: "0s"})
		}
		run, err := e.RunOnce(ctx, j)
		if !errors.Is(err, ctx.Err()) {
			t.Fatalf("unexpected error %v", err)
		}
		return run != nil
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, true},
		{-1, false},
		{-2, false},
		{2, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
