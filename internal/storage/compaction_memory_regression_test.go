package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Every five minutes compaction copied all summaries into memory, four times
// over, to find that nothing had changed: a server with five monitors rose
// from 150 to 450 MB, and one near its memory limit was killed.
func TestCompactionDoesNotCopyEverySummary(t *testing.T) {
	oldSync := walSyncSeam
	walSyncSeam = func(*os.File) error { return nil }
	defer func() { walSyncSeam = oldSync }()
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const souls, minutes = 3, 2 * 1440
	start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -20)
	values := make(map[string][]byte)
	total := 0
	for s := range souls {
		for i := range minutes {
			at := start.Add(time.Duration(i) * time.Minute)
			data, err := json.Marshal(JudgmentSummary{SoulID: fmt.Sprintf("soul-%d", s), WorkspaceID: "default",
				Resolution: "1min", BucketTime: at, Count: 1, SuccessCount: 1, MinLatency: 5, MaxLatency: 5, AvgLatency: 5})
			if err != nil {
				t.Fatal(err)
			}
			values[fmt.Sprintf("default/ts/soul-%d/1min/%d", s, at.Unix())] = data
			total += len(data)
		}
	}
	if err := db.PutAll(values); err != nil {
		t.Fatal(err)
	}
	values = nil

	ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
	compact := func() {
		if err := ts.compactToResolution(Resolution1Min, Resolution5Min, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	compact()

	// Control: every rollup is there and counts its five minutes.
	rollups, err := db.PrefixScan("default/ts/")
	if err != nil {
		t.Fatal(err)
	}
	built := 0
	for key, data := range rollups {
		var sum JudgmentSummary
		if json.Unmarshal(data, &sum) == nil && sum.Resolution == "5min" {
			built++
			if sum.Count != 5 {
				t.Fatalf("%s counts %d checks, want 5", key, sum.Count)
			}
		}
	}
	if built != souls*minutes/5 {
		t.Fatalf("%d rollups, want %d", built, souls*minutes/5)
	}
	rollups = nil

	// With a small GC percentage the heap stays close to what is in use.
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	runtime.GC()
	before := heap()
	stop, peak := make(chan struct{}), make(chan uint64)
	go func() {
		var most uint64
		for {
			most = max(most, heap())
			select {
			case <-stop:
				peak <- most
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	compact()
	close(stop)
	most := <-peak
	if extra := int64(most) - int64(before); extra > int64(total) {
		t.Errorf("EXPECTED: an unchanged run needs less memory than the %d kB of summaries ACTUAL: %d kB", total>>10, extra>>10)
	} else {
		t.Logf("summaries %d kB, extra memory %d kB", total>>10, extra>>10)
	}
}
