package sla

import "testing"

func TestShortBudgetBoundary(t *testing.T) {
	run := func(down float64) bool { return budget(99.9, 3, down).Met }
	for _, tc := range []struct {
		input float64
		want  bool
	}{
		{0.002, true},
		{0.003, true},
		{0.003000001, false},
		{0.002999999, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
