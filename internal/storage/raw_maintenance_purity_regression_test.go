package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRawMaintenancePurity(t *testing.T) {
	run := func(status core.SoulStatus) float64 {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		now := time.Now().UTC().Add(-time.Minute)
		for i, st := range []core.SoulStatus{core.SoulAlive, status} {
			if st == "" {
				continue
			}
			j := &core.Judgment{ID: string(rune('a' + i)), SoulID: "s", WorkspaceID: "default", Status: st, Timestamp: now.Add(time.Duration(i) * time.Second)}
			if err := ts.SaveJudgment(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := db.GetSoulPurity(ctx, "default", "s", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		summary, err := ts.GetPurityFromSummaries(ctx, "default", "s", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return raw - summary
	}
	for _, tc := range []struct {
		input core.SoulStatus
		want  float64
	}{
		{core.SoulDead, 0},
		{core.SoulEmbalmed, 0},
		{core.SoulAlive, 0},
		{"", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
