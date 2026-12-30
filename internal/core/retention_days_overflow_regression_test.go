package core

import (
	"math"
	"testing"
	"time"
)

func TestRetentionDaysOverflow(t *testing.T) {
	run := func(x int) time.Duration { r := RetentionConfig{}; CapRetention(&r, x); return r.Raw.Duration }
	for _, tc := range []struct {
		input int
		want  time.Duration
	}{
		{1, 24 * time.Hour},
		{106752, math.MaxInt64},
		{0, 0},
		{213504, math.MaxInt64},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
