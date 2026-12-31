package probe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A heartbeat monitor turned on after a long pause was down at once: its
// deadline counted from the last ping before the pause.
func TestResumedHeartbeatWaitsForAPing(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	c := NewHeartbeatChecker(nil)
	c.SetClock(func() time.Time { return now })
	soul := &core.Soul{ID: "s", Type: core.CheckHeartbeat, Enabled: true, CreatedAt: now.Add(-90 * 24 * time.Hour),
		Weight: core.Duration{Duration: time.Hour}, Heartbeat: &core.HeartbeatConfig{}}
	c.RecordPing("s", core.HeartbeatSuccess, now.Add(-30*24*time.Hour), "")
	if j, err := c.Judge(context.Background(), soul); err != nil || j.Status != core.SoulAlive {
		t.Fatalf("the ping itself: %+v, %v", j, err)
	}
	soul.Heartbeat.WatchedSince = now
	if j, err := c.Judge(context.Background(), soul); !errors.Is(err, ErrNoJudgment) {
		t.Fatalf("just turned on: %+v, %v", j, err)
	}
	now = now.Add(91 * time.Minute)
	if j, err := c.Judge(context.Background(), soul); err != nil || j.Status != core.SoulDead {
		t.Fatalf("no ping for a full interval: %+v, %v", j, err)
	}
}
