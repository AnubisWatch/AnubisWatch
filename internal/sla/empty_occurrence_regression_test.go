package sla

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestEmptyOccurrenceRange(t *testing.T) {
	run := func(from, to time.Duration) int {
		w := &core.MaintenanceWindow{StartTime: at(0), EndTime: at(10)}
		return len(Occurrences(w, at(from), at(to)))
	}
	for _, tc := range []struct {
		from, to time.Duration
		want     int
	}{
		{4, 5, 1},
		{4, 4, 0},
		{5, 4, 0},
		{10, 11, 0},
	} {
		if got := run(tc.from, tc.to); got != tc.want {
			t.Errorf("Occurrences case %+v returned %v", tc, got)
		}
	}
}
