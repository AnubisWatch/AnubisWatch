package sla

import (
	"math"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMergedDurationOverflow(t *testing.T) {
	run := func(extra time.Duration) time.Duration {
		base := time.Date(1700, 1, 1, 0, 0, 0, 0, time.UTC)
		end := base.Add(time.Duration(math.MaxInt64) - time.Hour)
		ranges := []core.TimeRange{{Start: base, End: end}}
		if extra > 0 {
			start := end.Add(time.Hour)
			ranges = append(ranges, core.TimeRange{Start: start, End: start.Add(extra)})
		}
		return Total(ranges)
	}
	for _, tc := range []struct {
		input time.Duration
		want  time.Duration
	}{
		{time.Hour, math.MaxInt64},
		{time.Hour + 1, math.MaxInt64},
		{0, math.MaxInt64 - time.Hour},
		{2 * time.Hour, math.MaxInt64},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
