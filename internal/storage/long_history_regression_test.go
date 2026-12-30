package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Asking for the newest checks decoded a soul's whole history. They are now
// looked up backwards from the end; every limit must still answer as a full
// read does, across gaps, both range bounds and checks the steps do not reach.
func TestNewestJudgmentsMatchAFullRead(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	now := time.Now().Truncate(time.Second)
	for i, age := range []time.Duration{0, time.Minute, 59 * time.Minute, time.Hour, 2 * time.Hour, 5 * time.Hour, 30 * time.Hour, 40 * 24 * time.Hour, 400 * 24 * time.Hour} {
		if err := db.SaveJudgment(ctx, &core.Judgment{ID: fmt.Sprintf("j%d", i), SoulID: "s", WorkspaceID: "default", Timestamp: now.Add(-age)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, start := range []time.Time{{}, now.Add(-41 * 24 * time.Hour), now.Add(-2 * time.Hour)} {
		for _, end := range []time.Time{now, now.Add(time.Nanosecond), now.Add(time.Hour), now.Add(-3 * time.Hour)} {
			all, err := db.ListJudgments(ctx, "s", start, end, 0)
			if err != nil {
				t.Fatal(err)
			}
			for limit := 1; limit <= 10; limit++ {
				got, err := db.ListJudgments(ctx, "s", start, end, limit)
				if err != nil {
					t.Fatal(err)
				}
				want := all[:min(limit, len(all))]
				if len(got) != len(want) {
					t.Fatalf("%v..%v limit %d: %d checks, want %d", start, end, limit, len(got), len(want))
				}
				for i := range want {
					if got[i].ID != want[i].ID {
						t.Errorf("%v..%v limit %d: check %d is %s, want %s", start, end, limit, i, got[i].ID, want[i].ID)
					}
				}
			}
		}
	}
	latest, err := db.GetLatestJudgment(ctx, "", "s")
	if err != nil || latest.ID != "j0" {
		t.Errorf("latest = %+v, %v; want j0", latest, err)
	}
}
