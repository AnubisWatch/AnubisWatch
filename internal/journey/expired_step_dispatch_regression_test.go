package journey

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
)

type aliveStepChecker struct{}

func (aliveStepChecker) Type() core.CheckType      { return "test-alive-step" }
func (aliveStepChecker) Validate(*core.Soul) error { return nil }
func (aliveStepChecker) Judge(context.Context, *core.Soul) (*core.Judgment, error) {
	return &core.Judgment{Status: core.SoulAlive}, nil
}

func init() { probe.RegisterChecker(aliveStepChecker{}) }

func TestExpiredStepDispatch(t *testing.T) {
	run := func(x string) bool {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if x == "cancel" {
			cancel()
		}
		if x == "expired" {
			var stop context.CancelFunc
			ctx, stop = context.WithDeadline(ctx, time.Unix(1, 0))
			defer stop()
		}
		e := NewExecutor(nil, newTestLogger())
		r := e.executeStep(ctx, &JourneyContext{}, core.JourneyStep{Type: "test-alive-step", Target: x}, 0)
		return r.Status == core.SoulAlive
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"live", true},
		{"cancel", false},
		{"expired", false},
		{"active", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
