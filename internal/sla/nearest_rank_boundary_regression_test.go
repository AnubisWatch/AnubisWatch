package sla

import "testing"

func TestNearestRankBoundary(t *testing.T) {
	run := func(x int) bool {
		var h histogram
		h.add(1, x)
		h.add(20, 100-x)
		q, _ := h.quantiles(float64(x) / 100)
		return q[0] < 2
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{50, true},
		{7, true},
		{14, true},
		{95, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
