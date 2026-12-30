package sla

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestIncidentDurationOverflow(t *testing.T) {
	run := func(n int) float64 {
		end := at(30 * 24 * time.Hour)
		inc := &core.Incident{StartedAt: at(0), ResolvedAt: &end}
		rows := make([]*core.Incident, n)
		for i := range rows {
			rows[i] = inc
		}
		count, mttr := IncidentStats(rows, at(0), end, nil)
		if mttr == nil || count != n {
			t.Fatal("invalid count")
		}
		return *mttr
	}
	for _, tc := range []struct {
		n    int
		want float64
	}{
		{1, 2592000},
		{4000, 2592000},
		{3558, 2592000},
		{3559, 2592000},
	} {
		if got := run(tc.n); got != tc.want {
			t.Errorf("IncidentStats case %+v returned %v", tc, got)
		}
	}
}
