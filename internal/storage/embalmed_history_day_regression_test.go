package storage

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestEmbalmedHistoryDay(t *testing.T) {
	run := func(x string) float64 {
		db := newTestDB(t)
		defer db.Close()
		var result float64
		synctest.Test(t, func(t *testing.T) {
			at := time.Now().UTC()
			for i, status := range []core.SoulStatus{core.SoulAlive, core.SoulStatus(x)} {
				j := &core.Judgment{ID: []string{"a", "b"}[i], SoulID: "s", Timestamp: at, Status: status}
				if err := db.SaveJudgment(context.Background(), j); err != nil {
					t.Fatal(err)
				}
			}
			days, err := db.GetUptimeHistory("s", 1)
			if err != nil || len(days) != 1 {
				t.Fatal(err)
			}
			result = days[0].Uptime
		})
		return result
	}
	for _, tc := range []struct {
		input string
		want  float64
	}{
		{"alive", 100},
		{"embalmed", 100},
		{"dead", 50},
		{"degraded", 50},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
