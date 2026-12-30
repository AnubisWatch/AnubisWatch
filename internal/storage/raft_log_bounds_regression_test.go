package storage

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The first and last index of the log were found by copying every entry of
// the log into memory, twice at each start of a cluster node.
func TestLogBoundsDoNotReadTheEntries(t *testing.T) {
	for _, engine := range []string{core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			db, err := NewEngine(core.StorageConfig{Path: t.TempDir(), Engine: engine}, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			log := NewCobaltDBLogStore(db)
			if first, err := log.FirstIndex(); first != 0 || err != nil {
				t.Fatalf("empty log: first %d, %v", first, err)
			}
			for i := uint64(98); i < 130; i++ { // two and three digits: not in key order
				if err := log.StoreLog(&core.RaftLogEntry{Index: i, Term: 1, Data: bytes.Repeat([]byte("x"), 200_000)}); err != nil {
					t.Fatal(err)
				}
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			first, err1 := log.FirstIndex()
			last, err2 := log.LastIndex()
			runtime.ReadMemStats(&after)
			if first != 98 || last != 129 || err1 != nil || err2 != nil {
				t.Errorf("control: first %d last %d, %v %v", first, last, err1, err2)
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
				t.Errorf("EXPECTED: under 1 MB for two numbers ACTUAL: %d MB", used>>20)
			}
		})
	}
}
