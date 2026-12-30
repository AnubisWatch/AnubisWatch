package journey

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestStepDeadline(t *testing.T) {
	run := func(ms int) time.Duration {
		var elapsed time.Duration
		synctest.Test(t, func(t *testing.T) {
			e := NewExecutor(nil, slog.Default())
			step := core.JourneyStep{Type: "journey-budget-test", Target: "2s", Timeout: core.Duration{Duration: time.Duration(ms) * time.Millisecond}}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			start := time.Now()
			res := e.executeStep(ctx, &JourneyContext{}, step, 0)
			elapsed = time.Since(start)
			if elapsed == 2*time.Second && res.Status != core.SoulAlive || elapsed < 2*time.Second && res.Status != core.SoulDead {
				t.Fatal(res)
			}
		})
		return elapsed
	}
	for _, tc := range []struct {
		input int
		want  time.Duration
	}{
		{2500, 2 * time.Second},
		{500, 500 * time.Millisecond},
		{0, 2 * time.Second},
		{1, time.Millisecond},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
