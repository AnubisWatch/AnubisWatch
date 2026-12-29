package storage

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Every view of a public status page decoded the whole history of each of its
// monitors, for the last result and again for the day the monitor was added:
// 0.3 s and 95 MB per monitor with 90 days of checks.
func TestStatusPageReadsOnlyWhatItShows(t *testing.T) {
	oldSync := walSyncSeam
	walSyncSeam = func(*os.File) error { return nil }
	defer func() { walSyncSeam = oldSync }()
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.SaveSoul(ctx, &core.Soul{ID: "shop", WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP}); err != nil {
		t.Fatal(err)
	}

	// 40 days of checks every five minutes. Counting into day summaries began
	// at noon of the first day, so that one is read from the checks.
	now := time.Now().UTC()
	first := now.Truncate(24*time.Hour).AddDate(0, 0, -39)
	var checks []*core.Judgment
	for at := first; at.Before(now); at = at.Add(5 * time.Minute) {
		status := core.SoulAlive
		if at.Sub(first) < 6*time.Hour { // a quarter of the first day
			status = core.SoulDead
		}
		checks = append(checks, &core.Judgment{ID: fmt.Sprintf("j%06d", len(checks)), SoulID: "shop",
			WorkspaceID: "default", Status: status, Timestamp: at})
	}
	if err := db.SaveJudgments(ctx, checks); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(liveSinceKey("default", "shop"), []byte(first.Add(12*time.Hour).Format(time.RFC3339Nano))); err != nil {
		t.Fatal(err)
	}
	allocated := func(read func()) int64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		read()
		runtime.ReadMemStats(&after)
		return int64(after.TotalAlloc - before.TotalAlloc)
	}
	all := allocated(func() {
		if got, err := db.GetSoulJudgments("shop", 0); err != nil || len(got) != len(checks) {
			t.Fatalf("control: read %d of %d checks: %v", len(got), len(checks), err)
		}
	})

	if used := allocated(func() {
		got, err := db.GetSoulJudgments("shop", 1)
		if err != nil || len(got) != 1 || got[0].ID != checks[len(checks)-1].ID {
			t.Fatalf("last result = %v, %v", got, err)
		}
	}); used > all/10 {
		t.Errorf("last result: EXPECTED: under %d kB ACTUAL: %d kB, all checks take %d kB", all/10>>10, used>>10, all>>10)
	}

	if used := allocated(func() {
		days, err := db.GetUptimeHistory("shop", 90)
		if err != nil {
			t.Fatal(err)
		}
		for _, day := range days {
			if day.Date == first.Format("2006-01-02") && day.Uptime != 75 {
				t.Errorf("first day = %v%%, want 75%%", day.Uptime)
			}
		}
	}); used > all/5 {
		t.Errorf("daily bars: EXPECTED: under %d kB ACTUAL: %d kB, all checks take %d kB", all/5>>10, used>>10, all>>10)
	}
}

// Fewer results than asked for, or none, and one far in the future.
func TestGetSoulJudgmentsFindsWhateverThereIs(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	if got, err := db.GetSoulJudgments("s", 5); err != nil || len(got) != 0 {
		t.Fatalf("no results = %v, %v", got, err)
	}
	now := time.Now()
	for i, at := range []time.Time{now.AddDate(-3, 0, 0), now, now.AddDate(1, 0, 0)} {
		if err := db.SaveJudgment(context.Background(), &core.Judgment{ID: fmt.Sprintf("j%d", i), SoulID: "s", Timestamp: at}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.GetSoulJudgments("s", 5)
	if err != nil || len(got) != 3 || got[0].ID != "j2" || got[2].ID != "j0" {
		t.Fatalf("results = %v, %v", got, err)
	}
}
