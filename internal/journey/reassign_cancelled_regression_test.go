package journey

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestReassignCancelledParent(t *testing.T) {
	run := func(retire, changed bool) int {
		count := 0
		synctest.Test(t, func(t *testing.T) {
			e := NewExecutor(nil, newTestLogger())
			defer e.StopAll()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			blocked := false
			e.SetRunSaver(func(_ context.Context, _ *core.JourneyRun) error {
				if !blocked {
					blocked = true
					close(entered)
					<-release
				}
				return nil
			})
			j := persistenceJourneyFixture("old")
			e.Assign(ctx, []*core.JourneyConfig{j})
			<-entered
			if retire {
				cancel()
			}
			if changed {
				j = persistenceJourneyFixture("new")
			}
			e.Assign(context.Background(), []*core.JourneyConfig{j})
			close(release)
			synctest.Wait()
			count = len(e.Running())
		})
		return count
	}
	for _, tc := range []struct {
		retire, changed bool
		want            int
	}{
		{false, false, 1},
		{true, false, 1},
		{true, true, 1},
		{false, true, 1},
	} {
		if got := run(tc.retire, tc.changed); got != tc.want {
			t.Errorf("Assign case %+v returned %v", tc, got)
		}
	}
}
