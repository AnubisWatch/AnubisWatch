package probe

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testGatedHeartbeatRead struct {
	*hbStore
	entered, release chan struct{}
}

func (s *testGatedHeartbeatRead) GetHeartbeatState(ctx context.Context, ws, id string) (*core.HeartbeatState, error) {
	st, err := s.hbStore.GetHeartbeatState(ctx, ws, id)
	close(s.entered)
	<-s.release
	return st, err
}

func TestHeartbeatCancelledRead(t *testing.T) {
	run := func(retire, ping bool) bool {
		at := time.Unix(1700000000, 0).UTC()
		s := heartbeatSoul(at)
		source := &testGatedHeartbeatRead{newHBStore(), make(chan struct{}), make(chan struct{})}
		if ping {
			source.ping(s.ID, core.HeartbeatSuccess, at, "")
		}
		c := NewHeartbeatChecker(source)
		c.SetClock(func() time.Time { return at })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = c.Judge(ctx, s)
		}()
		<-source.entered
		if retire {
			cancel()
			c.Forget(s.ID)
		}
		close(source.release)
		<-done
		return c.progress[s.ID] != nil
	}
	for _, tc := range []struct {
		retire, ping bool
		want         bool
	}{
		{false, true, true},
		{true, true, false},
		{true, false, false},
		{false, false, true},
	} {
		if got := run(tc.retire, tc.ping); got != tc.want {
			t.Errorf("Judge case %+v returned %v", tc, got)
		}
	}
}
