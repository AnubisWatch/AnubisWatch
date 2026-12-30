package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestBufferedCurrentSample(t *testing.T) {
	run := func(mode string) int {
		m := NewManager(nil, newTestLogger())
		at := time.Unix(1700000000, 0)
		j := &core.Judgment{ID: "current", SoulID: "s", Timestamp: at, Status: core.SoulDead}
		var samples []rateSample
		if mode != "empty" {
			samples = append(samples, rateSample{at: at.Add(-time.Second), status: core.SoulAlive, id: "old"})
		}
		if mode == "untimed" {
			j.ID = ""
			j.Timestamp = time.Time{}
			samples = append(samples, rateSample{at: at.Add(-time.Millisecond), status: j.Status})
		}
		if mode == "present" || mode == "anonymous" {
			if mode == "anonymous" {
				j.ID = ""
			}
			samples = append(samples, rateSample{at: at, status: j.Status, id: j.ID})
		}
		m.rateSamples = map[string][]rateSample{rateKey(j): samples}
		count := 0
		for _, sample := range m.windowSamples(core.AlertCondition{}, j, at) {
			if sample.status == core.SoulDead {
				count++
			}
		}
		return count
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"empty", 1},
		{"prior", 1},
		{"present", 1},
		{"anonymous", 1}, {"untimed", 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
