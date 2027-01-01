package statuspage

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Pausing a monitor froze the public page at its last result: a service
// switched off while down was shown as an outage for good.
func TestPausedMonitorIsNotShownAtItsLastResult(t *testing.T) {
	now := time.Now()
	for _, last := range []core.SoulStatus{core.SoulDead, core.SoulAlive} {
		j := core.Judgment{ID: "j1", SoulID: "s1", Status: last, Timestamp: now.Add(-time.Hour)}
		if got := soulPageStatus(&core.Soul{ID: "s1", Enabled: true}, j, nil, now); got != string(last) {
			t.Errorf("running monitor: %q, want %q", got, last)
		}
		if got := soulPageStatus(&core.Soul{ID: "s1"}, j, nil, now); got != "unknown" {
			t.Errorf("monitor paused while %s: %q, want unknown", last, got)
		}
	}
}
