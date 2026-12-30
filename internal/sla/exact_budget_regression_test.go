package sla

import "testing"

func TestExactBudgetBoundary(t *testing.T) {
	run := func(target, down float64) bool { return budget(target, 1000, down).Met }
	for _, tc := range []struct {
		target, down float64
		want         bool
	}{
		{99.9, 0.999, true},
		{99.9, 1, true},
		{99.9, 1.001, false},
		{100, 0.000001, false},
		{99.99, 0.1, true},
	} {
		if got := run(tc.target, tc.down); got != tc.want {
			t.Errorf("budget case %+v returned %v", tc, got)
		}
	}
}
