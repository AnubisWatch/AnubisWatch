package core

import (
	"testing"
	"time"
)

func TestUnorderedIncidentUpdates(t *testing.T) {
	run := func(x string) int {
		now := time.Unix(1800000000, 0)
		old := now.Add(-2 * StatusIncidentHistoryWindow)
		inc := StatusIncident{StartedAt: old, ResolvedAt: &old, Status: StatusResolved}
		for _, v := range x {
			stamp := old
			if v == 'n' {
				stamp = now
			}
			inc.Updates = append(inc.Updates, IncidentUpdate{UpdatedAt: stamp})
		}
		p := &StatusPage{Incidents: []StatusIncident{inc}}
		return CompactStatusPage(p, now)
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"on", 0},
		{"no", 0},
		{"oo", 1},
		{"ono", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
