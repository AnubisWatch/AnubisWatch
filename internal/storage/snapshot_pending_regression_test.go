package storage

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/raft"
)

// A snapshot arriving from the leader is checked before it replaces the
// node's own, and a snapshot the node completes meanwhile leaves it alone.
func TestPendingSnapshotIsReadableAndSurvivesAnotherSnapshot(t *testing.T) {
	for _, key := range []string{"", "0123456789abcdef0123456789abcdef"} {
		db, err := NewEngine(core.StorageConfig{Path: t.TempDir(), Encryption: core.EncryptionConfig{Enabled: key != "", Key: key}}, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		s, err := NewFileSnapshotStore(db)
		if err != nil {
			t.Fatal(err)
		}
		image := bytes.Repeat([]byte("incoming"), 100000)
		sink, err := s.Create(1, 9, 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sink.Write(image); err != nil {
			t.Fatal(err)
		}
		writeFileSnapshot(t, s, 5, []byte("own"))

		pending := sink.(raft.PendingSnapshotSink)
		for range 2 {
			src, err := pending.Pending()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(src)
			src.Close()
			if err != nil || !bytes.Equal(got, image) {
				t.Fatalf("pending snapshot: %d bytes, %v", len(got), err)
			}
		}
		if _, err := sink.Write([]byte("x")); err == nil {
			t.Fatal("a complete snapshot accepted more data")
		}
		if metas, _ := s.List(); len(metas) != 1 || metas[0].Index != 5 {
			t.Fatalf("a pending snapshot is listed: %+v", metas)
		}
		if err := sink.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := pending.Pending(); err == nil {
			t.Fatal("a published snapshot is still pending")
		}
		if got, err := readFileSnapshot(s, sink.ID()); err != nil || !bytes.Equal(got, image) {
			t.Fatalf("published snapshot: %d bytes, %v", len(got), err)
		}

		// A cancelled transfer and one left by a crash are removed.
		sink, _ = s.Create(1, 10, 2, nil)
		if err := sink.Cancel(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.dir, "snapshot-1.tmp"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		writeFileSnapshot(t, s, 11, []byte("next"))
		if entries, _ := os.ReadDir(s.dir); len(entries) != 2 || len(s.writing) != 0 {
			t.Fatalf("files left behind: %v, %v", entries, s.writing)
		}
	}
}

// Installing a snapshot rewrote every value, also the ones the node had, and
// so doubled the write-ahead log.
func TestReplaceApplicationStateSkipsUnchangedValues(t *testing.T) {
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	state := map[string][]byte{"ws/empty": {}}
	for _, k := range []string{"ws/a", "ws/b", "ws/c"} {
		state[k] = bytes.Repeat([]byte(k), 100000)
	}
	if err := db.ReplaceApplicationState(state); err != nil {
		t.Fatal(err)
	}
	before := db.wal.currentSize()
	state["ws/b"] = []byte("changed")
	delete(state, "ws/c")
	if err := db.ReplaceApplicationState(state); err != nil {
		t.Fatal(err)
	}
	if grown := db.wal.currentSize() - before; grown > 2048 {
		t.Fatalf("restoring one changed key wrote %d bytes", grown)
	}
	for k, want := range state {
		if got, err := db.Get(k); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s = %d bytes, %v", k, len(got), err)
		}
	}
	if keys, _ := db.List("ws/"); len(keys) != 3 {
		t.Fatalf("keys after the restore: %v", keys)
	}
}
