package probe

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testHeartbeatStaleSnapshotSource struct {
	*hbStore
	first            atomic.Bool
	entered, release chan struct{}
}

func (s *testHeartbeatStaleSnapshotSource) GetHeartbeatState(ctx context.Context, w, id string) (*core.HeartbeatState, error) {
	st, err := s.hbStore.GetHeartbeatState(ctx, w, id)
	if s.first.CompareAndSwap(false, true) {
		close(s.entered)
		<-s.release
	}
	return st, err
}

func TestHeartbeatStaleSnapshot(t *testing.T) {
	run := func(age int, expired bool) bool {
		now := time.Unix(1700000000, 0)
		s := heartbeatSoul(now.Add(-time.Hour))
		src := &testHeartbeatStaleSnapshotSource{hbStore: newHBStore(), entered: make(chan struct{}), release: make(chan struct{})}
		if age >= 0 {
			src.ping(s.ID, core.HeartbeatSuccess, now.Add(-time.Duration(age)*time.Second), "")
		}
		c := NewHeartbeatChecker(src)
		c.SetClock(func() time.Time { return now })
		pingTime := now
		done := make(chan bool, 1)
		go func() {
			j, err := c.Judge(context.Background(), s)
			if expired {
				done <- j != nil && err == nil && j.Status == core.SoulDead && strings.Contains(j.Message, pingTime.UTC().Format(time.RFC3339))
				return
			}
			done <- j == nil && errors.Is(err, ErrNoJudgment)
		}()
		<-src.entered
		src.ping(s.ID, core.HeartbeatSuccess, now, "")
		j, err := c.Judge(context.Background(), s)
		if expired {
			now = now.Add(91 * time.Second)
		}
		close(src.release)
		if err != nil || j == nil || j.Status != core.SoulAlive {
			t.Fatal(j, err)
		}
		return <-done
	}
	for _, age := range []int{1, 120, -1, 90} {
		for _, expired := range []bool{false, true} {
			if !run(age, expired) {
				t.Errorf("stale read age %d seconds, expired %t", age, expired)
			}
		}
	}
}
