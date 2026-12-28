package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestGetStatsCountsWhatWasChecked(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	for _, id := range []string{"checked", "never-checked"} {
		if err := db.SaveSoul(ctx, &core.Soul{ID: id, Name: id, Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"}); err != nil {
			t.Fatal(err)
		}
	}
	for i, status := range []core.SoulStatus{core.SoulDead, core.SoulAlive, core.SoulAlive, core.SoulAlive} {
		if err := db.SaveJudgment(ctx, &core.Judgment{ID: core.GenerateID(), SoulID: "checked", Status: status,
			Duration: 40 * time.Millisecond, Timestamp: now.Add(time.Duration(i-10) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := db.GetStats(ctx, "default", now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalSouls != 2 || stats.AliveSouls != 1 || stats.DeadSouls != 0 {
		t.Errorf("a soul that was never checked is not down: %+v", stats)
	}
	if stats.TotalJudgments != 4 || stats.UptimePercent != 75 || stats.AvgResponseTime.Duration != 40*time.Millisecond {
		t.Errorf("checks %d, uptime %v, average %v; want 4, 75, 40ms", stats.TotalJudgments, stats.UptimePercent, stats.AvgResponseTime.Duration)
	}
}
