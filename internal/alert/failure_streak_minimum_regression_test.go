package alert

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestFailureStreakMinimum(t *testing.T) {
	run := func(mode string) bool {
		m := NewManager(nil, newTestLogger())
		j := &core.Judgment{SoulID: "s", Status: core.SoulAlive}
		cond := core.AlertCondition{Type: "consecutive_failures"}
		if mode == "positive" {
			cond.Threshold = 1
		}
		if mode == "dead" {
			j.Status = core.SoulDead
		}
		if mode == "nested" {
			cond = core.AlertCondition{Type: "compound", SubConditions: []core.AlertCondition{cond}}
		}
		rule := &core.AlertRule{ID: "r", Conditions: []core.AlertCondition{cond}}
		m.updateFailureStreak(rule.ID, j.SoulID, j.Status)
		return m.checkConditions(rule, core.SoulAlive, j)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"positive", false},
		{"zero", false},
		{"nested", false},
		{"dead", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
