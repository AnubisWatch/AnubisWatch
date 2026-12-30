package core

import "testing"

func TestResourceThresholdEquality(t *testing.T) {
	run := func(x uint64) float64 { return percent(x, 100) }
	for _, tc := range []struct {
		input uint64
		want  float64
	}{
		{25, 25},
		{29, 29},
		{57, 57},
		{100, 100},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
