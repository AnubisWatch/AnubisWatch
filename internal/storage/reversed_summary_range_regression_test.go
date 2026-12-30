package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestReversedSummaryRange(t *testing.T) {
	run := func(x int) int {
		db := newTestDB(t)
		defer db.Close()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		at := time.Unix(1800000000, 0).UTC()
		ctx := context.Background()
		if err := ts.SaveJudgment(ctx, &core.Judgment{SoulID: "s", Timestamp: at, Status: core.SoulAlive}); err != nil {
			t.Fatal(err)
		}
		rows, err := ts.QuerySummaries(ctx, "default", "s", Resolution1Min, at.Add(30*time.Second), at.Add(time.Duration(x)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{31, 1},
		{29, 0},
		{30, 1},
		{0, 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
