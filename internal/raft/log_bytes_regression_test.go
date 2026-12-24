package raft

import (
	"encoding/json"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func newLogBytesNode(t *testing.T) (*Node, *InMemoryLogStore, *InMemorySnapshotStore) {
	t.Helper()
	cfg := newTestRaftNodeConfig()
	cfg.SnapshotThreshold, cfg.TrailingLogs = 8192, 1024
	logs, snapshots := NewInMemoryLogStore(), NewInMemorySnapshotStore()
	n, err := NewNode(cfg, logs, snapshots, NewStorageFSM(NewInMemoryStorage()), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	return n, logs, snapshots
}

// apply commits count writes of size bytes to one key, as a monitor that stays
// down does with its incident.
func applyLarge(t *testing.T, n *Node, count, size int) {
	t.Helper()
	data, err := json.Marshal(core.FSMCommand{Op: core.FSMSet, Key: "default/alerts/incidents/a", Value: make([]byte, size)})
	if err != nil {
		t.Fatal(err)
	}
	for range count {
		n.mu.Lock()
		if err := n.appendEntry(core.RaftLogEntry{Term: 1, Type: core.LogCommand, Data: data}); err != nil {
			t.Fatal(err)
		}
		last := n.lastLogIndexLocked()
		n.commitIndex = last
		n.mu.Unlock()
		n.processCommitted(last)
		n.maybeTakeSnapshot()
	}
}

// The log was compacted by its number of entries only. 8192 rewrites of one
// 60 kB incident held 700 MB in memory and on disk, for 8 MB of data.
func TestLogIsBoundedInBytes(t *testing.T) {
	n, _, snapshots := newLogBytesNode(t)
	applyLarge(t, n, 1000, 60_000)

	n.mu.RLock()
	size, entries := n.logBytesLocked(0), len(n.log)
	n.mu.RUnlock()
	if limit := maxLogBytes + maxTrailingBytes + 1<<20; size > limit {
		t.Fatalf("log holds %d MB in %d entries, want at most %d MB", size>>20, entries, limit>>20)
	}
	if metas, err := snapshots.List(); err != nil || len(metas) == 0 {
		t.Fatalf("no snapshot was taken: %v", err)
	}
	if entries < 10 {
		t.Fatalf("only %d entries kept: a follower slightly behind needs a snapshot", entries)
	}
}

// 64 large entries in one request exceed the transport's frame limit, so a
// follower that far behind could never catch up.
func TestAppendEntriesFitTheTransport(t *testing.T) {
	n, _, _ := newLogBytesNode(t)
	applyLarge(t, n, 20, 500_000)
	entries := n.getEntriesAfter(n.logBase+1, 64)
	frame, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 || len(frame) > maxTransportPayload/2 {
		t.Fatalf("%d entries make a frame of %d MB", len(entries), len(frame)>>20)
	}
	// An entry larger than the limit is still sent, alone.
	applyLarge(t, n, 2, maxAppendBytes)
	n.mu.RLock()
	last := n.lastLogIndexLocked()
	n.mu.RUnlock()
	if got := n.getEntriesAfter(last-1, 64); len(got) != 1 {
		t.Fatalf("%d entries for an oversized one, want 1", len(got))
	}
}
