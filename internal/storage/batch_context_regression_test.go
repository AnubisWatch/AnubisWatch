package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestBatchContextReplay(t *testing.T) {
	run := func(ws string, repeats int) int {
		db := newTestDB(t)
		defer db.Close()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		ctx := core.ContextWithWorkspaceID(context.Background(), "tenant")
		j := &core.Judgment{ID: "j", SoulID: "s", Timestamp: time.Unix(1700000000, 0).UTC(), Status: core.SoulAlive}
		for i := 0; i < repeats; i++ {
			j.WorkspaceID = ws
			if err := ts.SaveJudgments(ctx, []*core.Judgment{j}); err != nil {
				t.Fatal(err)
			}
		}
		j.WorkspaceID = "tenant"
		return judgmentRollupCount(t, db, j, Resolution1Min)
	}
	for _, tc := range []struct {
		ws      string
		repeats int
		want    int
	}{
		{"tenant", 2, 1},
		{"", 2, 1},
		{"", 3, 1},
		{"", 1, 1},
	} {
		if got := run(tc.ws, tc.repeats); got != tc.want {
			t.Errorf("SaveJudgments case %+v returned %v", tc, got)
		}
	}
}
