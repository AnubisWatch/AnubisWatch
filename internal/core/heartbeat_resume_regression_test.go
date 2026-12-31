package core

import (
	"testing"
	"time"
)

func TestRestartHeartbeatDeadline(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	earlier := now.Add(-time.Hour)
	beat := func(enabled bool, interval time.Duration) *Soul {
		return &Soul{Type: CheckHeartbeat, Enabled: enabled, Weight: Duration{Duration: interval}, Heartbeat: &HeartbeatConfig{WatchedSince: earlier}}
	}
	for _, c := range []struct {
		name          string
		before, after *Soul
		want          time.Time
	}{
		{"turned on", beat(false, time.Hour), beat(true, time.Hour), now},
		{"shorter interval", beat(true, 24*time.Hour), beat(true, time.Hour), now},
		{"was another type", &Soul{Type: CheckHTTP, Enabled: true}, beat(true, time.Hour), now},
		// An edit must not hide a job that is overdue.
		{"renamed", beat(true, time.Hour), beat(true, time.Hour), earlier},
		{"longer interval", beat(true, time.Hour), beat(true, 24*time.Hour), earlier},
		{"turned off", beat(true, time.Hour), beat(false, time.Hour), earlier},
	} {
		c.after.Heartbeat.WatchedSince = now.Add(time.Hour) // whatever the client sent
		c.after.RestartHeartbeatDeadline(c.before, now)
		if got := c.after.Heartbeat.WatchedSince; !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
