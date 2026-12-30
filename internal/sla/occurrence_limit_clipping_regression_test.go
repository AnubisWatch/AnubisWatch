package sla

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestOccurrenceLimitClipping(t *testing.T) {
	run := func(offset int) int {
		start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		w := &core.MaintenanceWindow{StartTime: start, EndTime: start.Add(time.Hour), Recurring: "daily"}
		from := start.AddDate(0, 0, offset)
		return len(Occurrences(w, from, from.AddDate(0, 0, maxOccurrences)))
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{0, maxOccurrences},
		{30, maxOccurrences},
		{1, maxOccurrences},
		{500, maxOccurrences},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
