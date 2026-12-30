package sla

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestEmptyOverlap(t *testing.T) {
	run := func(a, b time.Duration) bool { return Overlaps([]core.TimeRange{rng(0, 10)}, at(a), at(b)) }
	for _, tc := range []struct {
		a, b time.Duration
		want bool
	}{
		{4, 5, true},
		{4, 4, false},
		{5, 4, false},
		{10, 11, false},
	} {
		if got := run(tc.a, tc.b); got != tc.want {
			t.Errorf("Overlaps case %+v returned %v", tc, got)
		}
	}
}
