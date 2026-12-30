package sla

import (
	"testing"
)

func TestBudgetUptimeEquality(t *testing.T) {
	run := func(down float64) bool { return budget(72.2, 1000, down).Met }
	for _, tc := range []struct {
		input float64
		want  bool
	}{{277, true}, {278, true}, {279, false}, {278.00001, false}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
