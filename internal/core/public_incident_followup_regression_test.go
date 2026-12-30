package core

import (
	"testing"
	"time"
)

func TestPublicIncidentFollowup(t *testing.T) {
	run := func(x int) int {
		now := time.Unix(1800000000, 0)
		old := now.Add(-2 * StatusIncidentHistoryWindow)
		inc := StatusIncident{StartedAt: old, ResolvedAt: &old, Status: StatusResolved, Updates: []IncidentUpdate{{UpdatedAt: now.Add(-time.Duration(x) * StatusIncidentHistoryWindow)}}}
		if x < 0 {
			inc.StartedAt = now
		}
		return len(PublicIncidentHistory([]StatusIncident{inc}, now))
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{-1, 1},
		{0, 1},
		{1, 1},
		{2, 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
