package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestBatchReplayReadFailure(t *testing.T) {
	run := func(mode string) bool {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		j := &core.Judgment{ID: "replay", SoulID: "s", WorkspaceID: "default", Status: core.SoulAlive, Timestamp: time.Unix(3600, 0)}
		if mode != "new" {
			if err := ts.SaveJudgment(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "single" || mode == "batch" {
			k, err := db.Get("default/judgment-idx/replay")
			if err != nil {
				t.Fatal(err)
			}
			if err = db.Put(string(k), []byte("{")); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		if mode == "single" {
			err = ts.SaveJudgment(ctx, j)
		} else {
			err = ts.SaveJudgments(ctx, []*core.Judgment{j})
		}
		if err != nil {
			rows, qerr := ts.QuerySummaries(ctx, "default", "s", Resolution1Hour, j.Timestamp, j.Timestamp)
			if qerr != nil || len(rows) != 1 || rows[0].Count != 1 {
				t.Fatal("summary changed")
			}
		}
		return err != nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"single", true},
		{"batch", true},
		{"new", false},
		{"repeat", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
