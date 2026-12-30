package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestSummaryTimeKeyWidth(t *testing.T) {
	run := func(sec int64) int {
		db := newTestDB(t)
		defer db.Close()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		ctx := context.Background()
		at := time.Unix(sec, 0).UTC().Truncate(time.Minute)
		for _, offset := range []time.Duration{-2, 0, 2} {
			j := &core.Judgment{SoulID: "s", Timestamp: at.Add(offset * time.Minute), Status: core.SoulAlive}
			if err := ts.SaveJudgment(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := ts.QuerySummaries(ctx, "default", "s", Resolution1Min, at.Add(-time.Minute), at.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && !rows[0].BucketTime.Equal(at) {
			t.Fatal("wrong bucket")
		}
		return len(rows)
	}
	for _, tc := range []struct {
		sec  int64
		want int
	}{
		{1700000000, 1},
		{1000000000, 1},
		{-600, 1},
		{0, 1},
	} {
		if got := run(tc.sec); got != tc.want {
			t.Errorf("QuerySummaries case %+v returned %v", tc, got)
		}
	}
}
