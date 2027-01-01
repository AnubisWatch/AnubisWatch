package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type countingBackend struct {
	backend
	scans int
}

func (c *countingBackend) scan(start, end string, keysOnly bool, fn func(key string, value []byte) bool) error {
	c.scans++
	return c.backend.scan(start, end, keysOnly, fn)
}

// Looking for the latest check of a monitor that has none took a query for
// each doubling of an hour back to 2001, so a status page over thousands of
// such monitors took seconds.
func TestLatestCheckOfANeverCheckedMonitorIsCheap(t *testing.T) {
	db := openStore(t, t.TempDir(), core.StorageEngineSQLite, "")
	ctx, now := context.Background(), time.Now()
	if err := db.SaveJudgment(ctx, &core.Judgment{ID: "old", SoulID: "stale", WorkspaceID: "default", Status: core.SoulDead, Timestamp: now.Add(-100 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	counter := &countingBackend{backend: db.kv}
	db.kv = counter
	latest := func(soul string) []*core.Judgment {
		t.Helper()
		found, err := db.ListJudgmentsNoCtx(soul, time.Time{}, now.Add(time.Hour), 1)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if found := latest("never"); found == nil || len(found) != 0 || counter.scans > 2 {
		t.Errorf("never checked: %d results after %d scans, want none after at most 2", len(found), counter.scans)
	}
	if found := latest("stale"); len(found) != 1 || found[0].ID != "old" {
		t.Errorf("last checked 100 days ago: %v", found)
	}
}
