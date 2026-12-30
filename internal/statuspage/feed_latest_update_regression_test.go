package statuspage

import (
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestFeedLatestUpdate(t *testing.T) {
	run := func(x string) bool {
		now := time.Unix(1700000000, 0)
		inc := core.StatusIncident{StartedAt: now, Status: core.StatusInvestigating}
		for _, v := range x {
			inc.Updates = append(inc.Updates, core.IncidentUpdate{Message: string(v), UpdatedAt: now.Add(time.Duration(v) * time.Second)})
		}
		feed := rssPageItems(&core.StatusPage{Incidents: []core.StatusIncident{inc}}, nil, "", now)
		return strings.Contains(feed, "<description>z</description>")
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"az", true},
		{"za", true},
		{"azb", true},
		{"ab", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
