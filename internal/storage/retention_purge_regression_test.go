package storage

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// holdSyncs replaces the WAL fsync by one that waits for release and counts
// itself; entered is closed by the first one.
func holdSyncs(t *testing.T) (entered, release chan struct{}, syncs *atomic.Int64) {
	t.Helper()
	entered, release, syncs = make(chan struct{}), make(chan struct{}), new(atomic.Int64)
	orig := walSyncSeam
	walSyncSeam = func(*os.File) error {
		if syncs.Add(1) == 1 {
			close(entered)
		}
		<-release
		return nil
	}
	t.Cleanup(func() { walSyncSeam = orig })
	return entered, release, syncs
}

func putAll(t *testing.T, db *CobaltDB, n int, key func(i int) string, value string) {
	t.Helper()
	values := make(map[string][]byte)
	for i := range n {
		values[key(i)] = []byte(value)
		if len(values) == 500 || i == n-1 {
			if err := db.putMany(values); err != nil {
				t.Fatal(err)
			}
			values = make(map[string][]byte)
		}
	}
}

func countKeys(t *testing.T, db *CobaltDB, prefix string) int {
	t.Helper()
	keys, err := db.List(prefix)
	if err != nil {
		t.Fatal(err)
	}
	return len(keys)
}

// Stopping the server used to wait until a running cleanup had deleted its
// whole backlog, at two fsyncs a judgment: past any service manager's timeout
// for a server that was down, or had never purged, for a while.
func TestRetentionStopInterruptsARunningCleanup(t *testing.T) {
	const n = 3000
	old := time.Now().Add(-48 * time.Hour)
	for _, tc := range []struct {
		name, prefix string
		key          func(i int) string
	}{
		{"judgments", "default/judgments/", func(i int) string {
			return fmt.Sprintf("default/judgments/s/%d/id%d", old.UnixNano()+int64(i), i)
		}},
		{"summaries", "default/ts/", func(i int) string {
			return fmt.Sprintf("default/ts/s/1min/%d", old.Unix()-int64(i)*60)
		}},
	} {
		for _, stop := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stop=%v", tc.name, stop), func(t *testing.T) {
				db := newTestDB(t)
				defer db.Close()
				putAll(t, db, n, tc.key, `{"soul_id":"s"}`)
				day := core.Duration{Duration: 24 * time.Hour}
				rm := NewRetentionManager(db, core.RetentionConfig{Raw: day, Minute: day, Day: "unlimited"}, "", newTestLogger())

				entered, release, syncs := holdSyncs(t)
				finished := make(chan struct{})
				if stop {
					rm.Start()
					<-entered // the cleanup is deleting
					go func() { rm.Stop(); close(finished) }()
					<-rm.stopCh // the stop was requested
				} else { // control: undisturbed, the cleanup deletes everything
					go func() { rm.runCleanup(); close(finished) }()
				}
				close(release)
				<-finished

				left := countKeys(t, db, tc.prefix)
				if stop && left == 0 {
					t.Errorf("Stop waited for all %d deletions (%d fsyncs)", n, syncs.Load())
				}
				if !stop && left != 0 {
					t.Errorf("%d of %d left after an undisturbed cleanup", left, n)
				}
			})
		}
	}
}

// The same holds for compaction: the first run over a long history writes one
// rollup, and fsync, for every five minutes of it.
func TestStopCompactionInterruptsARunningPass(t *testing.T) {
	const buckets = 200
	for _, stop := range []bool{true, false} {
		t.Run(fmt.Sprintf("stop=%v", stop), func(t *testing.T) {
			db := newTestDB(t)
			defer db.Close()
			start := truncateToResolution(time.Now().Add(-72*time.Hour), Resolution5Min).Unix()
			putAll(t, db, buckets, func(i int) string {
				return fmt.Sprintf("default/ts/s/1min/%d", start+int64(i)*300)
			}, `{"soul_id":"s","count":1,"success_count":1}`)
			var cfg core.TimeSeriesConfig
			cfg.Compaction.MinuteToFive.Duration = 24 * time.Hour
			ts := NewTimeSeriesStore(db, cfg, newTestLogger())
			ts.StartCompaction()

			entered, release, _ := holdSyncs(t)
			passed := make(chan struct{})
			go func() { _ = ts.runCompaction(); close(passed) }()
			<-entered
			if stop {
				ts.StopCompaction() // the loop itself is idle, so this returns
			}
			close(release)
			<-passed
			if !stop {
				ts.StopCompaction()
			}

			built := 0
			for i := range buckets {
				if _, err := db.Get(fmt.Sprintf("default/ts/s/5min/%d", start+int64(i)*300)); err == nil {
					built++
				}
			}
			if stop && built == buckets {
				t.Errorf("the pass wrote all %d rollups after the stop", buckets)
			}
			if !stop && built != buckets {
				t.Errorf("built %d of %d rollups", built, buckets)
			}
		})
	}
}

// Journey runs had no retention at all: they stayed in memory and on disk for
// ever, a journey a minute adding half a million a year.
func TestRetentionPurgesOldJourneyRuns(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	ctx := context.Background()
	now := time.Now()
	for _, run := range []*core.JourneyRun{
		{ID: "old", JourneyID: "j", WorkspaceID: "default", StartedAt: now.Add(-91 * 24 * time.Hour).UnixMilli()},
		{ID: "recent", JourneyID: "j", WorkspaceID: "default", StartedAt: now.Add(-89 * 24 * time.Hour).UnixMilli()},
	} {
		if err := db.SaveJourneyRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	// Runs used to be stored without their ID in the key.
	legacy := fmt.Sprintf("default/journey-runs/j/%d", now.Add(-100*24*time.Hour).UnixMilli())
	if err := db.Put(legacy, []byte(`{"id":"legacy"}`)); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		raw  time.Duration
		want int
	}{{0, 3}, {90 * 24 * time.Hour, 1}} { // control: 0 keeps everything
		rm := NewRetentionManager(db, core.RetentionConfig{Raw: core.Duration{Duration: tc.raw}, Day: "unlimited"}, "", newTestLogger())
		rm.runCleanup()
		runs, err := db.QueryJourneyRuns(ctx, "default", "j", 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) != tc.want || runs[0].ID != "recent" {
			t.Errorf("raw retention %v: %d runs left, want %d", tc.raw, len(runs), tc.want)
		}
	}
}

// Resolved incidents had no retention. They are kept for a year because SLA
// reports count them, whatever the periods configured for check results.
func TestRetentionPurgesIncidentsResolvedOverAYearAgo(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	now := time.Now()
	ago := func(days int) *time.Time { at := now.Add(-time.Duration(days) * 24 * time.Hour); return &at }
	for _, inc := range []*core.Incident{
		{ID: "expired", WorkspaceID: "default", Status: core.IncidentResolved, StartedAt: *ago(400), ResolvedAt: ago(367)},
		{ID: "expired-other", WorkspaceID: "ops", Status: core.IncidentResolved, StartedAt: *ago(400), ResolvedAt: ago(367)},
		{ID: "within", WorkspaceID: "default", Status: core.IncidentResolved, StartedAt: *ago(400), ResolvedAt: ago(365)},
		{ID: "open", WorkspaceID: "default", Status: core.IncidentOpen, StartedAt: *ago(400)},
		{ID: "acknowledged", WorkspaceID: "ops", Status: core.IncidentAcked, StartedAt: *ago(400), AckedAt: ago(399)},
	} {
		if err := db.SaveIncident(inc); err != nil {
			t.Fatal(err)
		}
	}
	rm := NewRetentionManager(db, core.RetentionConfig{Day: "unlimited"}, "", newTestLogger())
	rm.runCleanup()
	rm.runCleanup()

	for id, want := range map[string]bool{"expired": false, "expired-other": false, "within": true, "open": true, "acknowledged": true} {
		if _, err := db.GetIncident(id); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", id, err == nil, want)
		}
	}
	left, err := db.ListIncidents()
	if err != nil || len(left) != 3 {
		t.Errorf("%d incidents left (%v), want 3", len(left), err)
	}
}
