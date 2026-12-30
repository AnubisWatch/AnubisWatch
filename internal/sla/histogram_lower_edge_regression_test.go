package sla

import (
	"math"
	"testing"
)

func TestHistogramLowerEdge(t *testing.T) {
	run := func(x int) bool {
		for i := 0; i < x; i++ {
			if histIndex(histMinMs*math.Pow(histGamma, float64(i))) != i+1 {
				return false
			}
		}
		return true
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, true},
		{100, true},
		{10, true},
		{999, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
