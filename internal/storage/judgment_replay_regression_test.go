package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestSingleJudgmentReplay(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
	j := &core.Judgment{WorkspaceID: "default", SoulID: "s", Timestamp: time.Unix(1700000000, 0).UTC(), Status: core.SoulAlive}
	for _, id := range []string{"a", "b", "a"} {
		j.ID = id
		if err := ts.SaveJudgment(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
	for _, res := range []TimeResolution{Resolution1Min, Resolution1Hour, Resolution1Day} {
		if got := judgmentRollupCount(t, db, j, res); got != 2 {
			t.Errorf("%s count = %d, want 2", res, got)
		}
	}
}
