package probe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type seedReadFixture struct {
	*hbStore
	err error
}

func (s *seedReadFixture) LatestJudgment(ctx context.Context, ws, id string) (*core.Judgment, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.hbStore.LatestJudgment(ctx, ws, id)
}

func TestHeartbeatSeedReadFailure(t *testing.T) {
	run := func(fail, previous bool) string {
		at := time.Unix(1700000000, 0).UTC()
		s := heartbeatSoul(at)
		source := &seedReadFixture{hbStore: newHBStore()}
		source.ping(s.ID, core.HeartbeatSuccess, at, "")
		if previous {
			source.judgments = []*core.Judgment{{SoulID: s.ID, Timestamp: at, Status: core.SoulAlive}}
		}
		c := NewHeartbeatChecker(source)
		c.SetClock(func() time.Time { return at })
		if fail {
			source.err = errors.New("read failed")
		}
		j, err := c.Judge(context.Background(), s)
		if fail {
			if j != nil {
				return "duplicate"
			}
			if !errors.Is(err, source.err) {
				return "lost error"
			}
			source.err = nil
			j, err = c.Judge(context.Background(), s)
		}
		if errors.Is(err, ErrNoJudgment) && j == nil {
			return "skip"
		}
		if err != nil || j == nil {
			t.Fatal(err)
		}
		return string(j.Status)
	}
	for _, tc := range []struct {
		fail, previous bool
		want           string
	}{
		{false, true, "skip"},
		{true, true, "skip"},
		{true, false, "alive"},
		{false, false, "alive"},
	} {
		if got := run(tc.fail, tc.previous); got != tc.want {
			t.Errorf("Judge case %+v returned %v", tc, got)
		}
	}
}
