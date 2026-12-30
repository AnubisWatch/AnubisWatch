package cluster

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testMoveBarrier struct {
	slog.Handler
	once             sync.Once
	entered, release chan struct{}
}

func (h *testMoveBarrier) Enabled(context.Context, slog.Level) bool { return true }
func (h *testMoveBarrier) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Soul moved" {
		h.once.Do(func() { close(h.entered); <-h.release })
	}
	return nil
}

func TestRebalancePublication(t *testing.T) {
	run := func(n int, remove bool) int {
		d := NewDistributor("a", "east", StrategyRoundRobin, newTestLogger())
		d.RegisterNode("a", "east")
		for i := 0; i < n; i++ {
			if _, err := d.AssignSoul(&core.Soul{ID: fmt.Sprint(i)}); err != nil {
				t.Fatal(err)
			}
		}
		d.RegisterNode("b", "east")
		gate := &testMoveBarrier{Handler: slog.DiscardHandler, entered: make(chan struct{}), release: make(chan struct{})}
		d.logger = slog.New(gate)
		done := make(chan struct{})
		go func() {
			defer close(done)
			d.checkAndRebalance()
		}()
		select {
		case <-gate.entered:
		case <-done:
			t.Fatal("no move")
		}
		if remove {
			for i := 0; i < n; i++ {
				d.UnassignSoul(fmt.Sprint(i))
			}
		}
		close(gate.release)
		<-done
		return len(d.GetSoulsForNode("b"))
	}
	for _, tc := range []struct {
		n      int
		remove bool
		want   int
	}{
		{4, false, 2},
		{4, true, 0},
		{6, true, 0},
		{2, false, 1},
	} {
		if got := run(tc.n, tc.remove); got != tc.want {
			t.Errorf("checkAndRebalance case %+v returned %v", tc, got)
		}
	}
}
