package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMaintenanceRollupParity(t *testing.T) {
	run := func(mode string) int {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		start := time.Unix(172800, 0).UTC()
		setLiveSince(t, db, start.Add(-time.Hour))
		js := []*core.Judgment{{ID: "ok", SoulID: "up", WorkspaceID: "default", Status: core.SoulAlive, Timestamp: start}}
		if mode != "control" {
			js = append(js, &core.Judgment{ID: "maint", SoulID: "up", WorkspaceID: "default", Status: core.SoulEmbalmed, Timestamp: start.Add(time.Minute)})
		}
		if mode == "batch" {
			if err := ts.SaveJudgments(ctx, js); err != nil {
				t.Fatal(err)
			}
		} else {
			for _, j := range js {
				if err := ts.SaveJudgment(ctx, j); err != nil {
					t.Fatal(err)
				}
			}
		}
		if len(js) > 1 {
			if _, err := db.GetJudgmentByID(ctx, "default", "maint"); err != nil {
				t.Fatal(err)
			}
		}
		end := start.Add(time.Hour)
		h := SLAHorizons{}
		if mode == "daily" {
			end = start.Add(24 * time.Hour)
			h.HourSince = end
		}
		got, err := db.CollectSLA(ctx, "default", "up", start, end, nil, h)
		if err != nil {
			t.Fatal(err)
		}
		if got.Up != 1 || got.Sources.Raw != 0 {
			t.Fatal(got)
		}
		return got.Checks - rawTally(js, start, end, nil).Checks
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"control", 0},
		{"single", 0},
		{"batch", 0},
		{"daily", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
