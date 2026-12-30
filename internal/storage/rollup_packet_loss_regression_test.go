package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRollupPacketLoss(t *testing.T) {
	run := func(mode string) float64 {
		db := newTestDB(t)
		defer db.Close()
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		base := time.Unix(3600, 0).UTC()
		sources := []*JudgmentSummary{{BucketTime: base, Count: 1, PacketLossAvg: 80},
			{BucketTime: base.Add(time.Minute), Count: 3}}
		save := func() {
			if err := ts.aggregateAndSave("default", "a", Resolution1Hour, base, sources); err != nil {
				t.Fatal(err)
			}
		}
		save()
		if mode == "retained" || mode == "change" {
			current := map[string]*JudgmentSummary{"3660": {BucketTime: base.Add(time.Minute), Count: 3, PacketLossAvg: 40}}
			if mode == "change" {
				current["3600"] = sources[0]
			}
			var changed bool
			sources, changed = ts.rollupSources("default/ts/a/"+string(Resolution1Hour)+"/3600", current)
			if !changed {
				return -1
			}
			save()
		}
		rows, err := ts.QuerySummaries(context.Background(), "default", "a", Resolution1Hour, base, base)
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows %v err %v", rows, err)
		}
		if mode == "count" {
			return float64(rows[0].Count)
		}
		return rows[0].PacketLossAvg
	}
	for _, tc := range []struct {
		input string
		want  float64
	}{
		{"count", 4},
		{"loss", 20},
		{"retained", 50},
		{"change", 50},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
