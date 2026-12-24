package storage

import (
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The checkpoint threshold was twice what the WAL held at start. After a node
// started with a 700 MB Raft log and compacted it to a few MB, the file kept
// its size until it reached 1.4 GB, and every restart read all of it.
func TestCheckpointReclaimsDataDeletedSinceStart(t *testing.T) {
	cfg := core.StorageConfig{Path: t.TempDir()}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := NewEngine(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	value := make([]byte, 100_000)
	for i := range 150 {
		if err := db.Put(fmt.Sprintf("raft/log/%020d", i), value); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Put("default/souls/a", []byte("kept")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if db, err = NewEngine(cfg, logger); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	before := db.wal.currentSize()
	db.maybeCheckpoint()
	if db.wal.currentSize() != before {
		t.Fatal("a WAL of live data was rewritten")
	}
	if err := db.DeletePrefix("raft/log/"); err != nil {
		t.Fatal(err)
	}
	db.maybeCheckpoint()
	if after := db.wal.currentSize(); before < 2*minWALCheckpointBytes || after > 10_000 {
		t.Fatalf("WAL went from %d to %d bytes, want the deleted data gone", before, after)
	}
	if got, err := db.Get("default/souls/a"); err != nil || string(got) != "kept" {
		t.Fatalf("live key = %q, %v", got, err)
	}
}
