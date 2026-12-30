package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRateHistoryIdentity(t *testing.T) {
	run := func(mode string) bool {
		at := time.Unix(1000, 0)
		current := &core.Judgment{ID: "now", SoulID: "s", Timestamp: at, Status: core.SoulDead}
		old := &core.Judgment{ID: "old", SoulID: "s", Timestamp: at.Add(-time.Second), Status: core.SoulAlive}
		history := []*core.Judgment{old}
		if mode != "single" {
			copyOfOld := *old
			if mode == "distinct" {
				copyOfOld.ID = "other"
			}
			if mode == "noid" {
				old.ID = ""
				copyOfOld.ID = ""
			}
			history = append(history, &copyOfOld)
		}
		m := NewManager(&rateHistoryStorage{judgments: history}, newTestLogger())
		return m.failureRateCondition(core.AlertCondition{Threshold: 50}, current)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"single", true},
		{"duplicate", true},
		{"distinct", false},
		{"noid", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
