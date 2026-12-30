package sla

import (
	"testing"
	"time"
)

func TestFractionalBucketBoundary(t *testing.T) {
	run := func(n int) bool {
		var tally Tally
		for i := 0; i < n; i++ {
			tally.AddBucket(time.Second, 10, 9, 0, SourceRaw)
		}
		target := 90.0
		if n == 0 {
			target = 100
			tally.DowntimeSeconds = 1e-12
		}
		if n == 4 {
			tally.DowntimeSeconds += 1e-12
		}
		return budget(target, tally.CoveredSeconds, tally.DowntimeSeconds).Met
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, true},
		{3, true},
		{4, false},
		{0, false},
		{6, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
