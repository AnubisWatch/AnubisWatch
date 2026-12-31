package probe

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A runner started after a restart, or on another cluster node, did not know
// the previous status. A rule "from alive to dead" missed an outage that began
// meanwhile, and a recovery went unnoticed.
func TestFirstResultIsComparedWithTheStoredOne(t *testing.T) {
	for _, c := range []struct {
		name        string
		stored, now core.SoulStatus
		age         time.Duration
		want        core.SoulStatus
	}{
		{"went down during the restart", core.SoulAlive, core.SoulDead, time.Minute, core.SoulAlive},
		{"went down during a long stop", core.SoulAlive, core.SoulDead, 72 * time.Hour, core.SoulAlive},
		{"came back during the restart", core.SoulDead, core.SoulAlive, time.Minute, core.SoulDead},
		{"still up", core.SoulAlive, core.SoulAlive, time.Minute, core.SoulAlive},
		// It may not have been announced yet: as before, it counts as new.
		{"still down", core.SoulDead, core.SoulDead, time.Minute, ""},
		{"never checked", "", core.SoulDead, 0, ""},
	} {
		h := newRetryHarness(t, retrySoul(0, 0), EngineConfig{}, c.now)
		store := &windowedLatestStore{recordingProbeStorage: recordingProbeStorage{souls: map[string]*core.Soul{}}}
		if c.stored != "" {
			store.latest = &core.Judgment{Status: c.stored, Timestamp: h.clock.Now().Add(-c.age)}
		}
		h.engine.store = store
		r := &soulRunner{soul: retrySoul(0, 0), interval: h.runner.interval}
		h.engine.restoreRunnerFlap(context.Background(), r)
		if got := r.swapStatus(c.now); got != c.want {
			t.Errorf("%s: previous status %q, want %q", c.name, got, c.want)
		}
		if got := r.swapStatus(core.SoulDegraded); got != c.now {
			t.Errorf("%s: second result compared with %q, want %q", c.name, got, c.now)
		}
	}
}
