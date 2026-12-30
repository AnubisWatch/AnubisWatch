package cluster

import "testing"

func TestNegativeLoadReport(t *testing.T) {
	run := func(count int) int {
		d := NewDistributor("n", "r", StrategyRoundRobin, newTestLogger())
		d.RegisterNode("n", "r")
		d.UpdateNodeLoad("n", 0, 0, 3)
		d.UpdateNodeLoad("n", 0, 0, count)
		return d.GetLoadDistribution()["n"].SoulCount
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{2, 2},
		{-1, 3},
		{0, 0},
		{-100, 3},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
