package sla

import "testing"

func TestIndependentBudgetTotals(t *testing.T) {
	run := func(mode string) bool {
		target := 100.0
		r := Build(&Tally{DowntimeSeconds: 0.0004}, 10, 0, nil)
		if mode != "original" {
			r.MonitoredSeconds = 20
		}
		if mode == "edited" {
			r.DowntimeSeconds = 1
		}
		if mode == "assembled" {
			r = Report{MonitoredSeconds: 20}
		}
		ApplyBudget(&r, &target)
		return r.ErrorBudget.Met
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"original", false},
		{"period", false},
		{"edited", false},
		{"assembled", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
