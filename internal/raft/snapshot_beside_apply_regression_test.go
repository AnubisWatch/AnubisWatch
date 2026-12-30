package raft

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// capturingStore hands out captures whose reading waits for a gate.
type capturingStore struct {
	*InMemoryStorage
	reading chan struct{}
	gate    chan struct{}
	closed  atomic.Int32
}

func (s *capturingStore) CaptureApplicationState() (StateCapture, error) {
	return &gatedCapture{s}, nil
}

type gatedCapture struct{ s *capturingStore }

func (c *gatedCapture) Each(fn func(string, []byte) error) error {
	close(c.s.reading)
	<-c.s.gate
	return fn("k", []byte("captured"))
}
func (c *gatedCapture) Close() error { c.s.closed.Add(1); return nil }

func nodeWritingSnapshot(t *testing.T) (*Node, *capturingStore) {
	t.Helper()
	store := &capturingStore{InMemoryStorage: NewInMemoryStorage(), reading: make(chan struct{}), gate: make(chan struct{})}
	n, err := NewNode(newTestRaftNodeConfig(), NewInMemoryLogStore(), NewInMemorySnapshotStore(), NewStorageFSM(store), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	n.snapshotThreshold = 2
	n.currentTerm = 2
	for i := uint64(1); i <= 3; i++ {
		n.log = append(n.log, *batchEntry(t, i, "", core.FSMCommand{Op: core.FSMSet, Key: "k", Value: fmt.Append(nil, i)}))
	}
	n.commitIndex = 3
	n.processCommitted(3)
	n.maybeTakeSnapshot()
	<-store.reading
	return n, store
}

// A snapshot from the leader can replace the state while an older one is being
// written here. Publishing that one would leave a gap between the snapshot and
// the log.
func TestInstalledSnapshotIsNotReplacedByAnOlderOneBeingWritten(t *testing.T) {
	n, store := nodeWritingSnapshot(t)
	image, _ := json.Marshal(map[string][]byte{"k": []byte("leader")})
	if !n.handleInstallSnapshot(&core.InstallSnapshotRequest{Term: 2, LeaderID: "leader", LastIncludedIndex: 9, LastIncludedTerm: 1, Data: image, Done: true}).Success {
		t.Fatal("snapshot from the leader refused")
	}
	close(store.gate)
	n.bg.Wait()

	metas, err := n.snapshot.List()
	if err != nil || len(metas) != 1 || metas[0].Index != 9 {
		t.Fatalf("snapshots %+v, %v; want only the leader's at index 9", metas, err)
	}
	if n.lastSnapshotIndex != 9 || n.logBase != 9 || n.snapshotInProgress.Load() || store.closed.Load() != 1 {
		t.Fatalf("last %d, base %d, in progress %t, captures closed %d", n.lastSnapshotIndex, n.logBase, n.snapshotInProgress.Load(), store.closed.Load())
	}
}

// Without the other snapshot the same one is published and shortens the log.
func TestSnapshotWrittenBesideApplyIsPublished(t *testing.T) {
	n, store := nodeWritingSnapshot(t)
	n.maybeTakeSnapshot() // one at a time: a second capture would panic
	close(store.gate)
	n.bg.Wait()
	metas, err := n.snapshot.List()
	if err != nil || len(metas) != 1 || metas[0].Index != 3 || n.lastSnapshotIndex != 3 || n.logBase == 0 || store.closed.Load() != 1 {
		t.Fatalf("snapshots %+v, %v; last %d, base %d, captures closed %d", metas, err, n.lastSnapshotIndex, n.logBase, store.closed.Load())
	}
}

func TestStoppingAbandonsTheSnapshotBeingWritten(t *testing.T) {
	n, store := nodeWritingSnapshot(t)
	n.running.Store(true)
	close(n.doneCh) // the loops were never started
	stopped := make(chan struct{})
	go func() { _ = n.Stop(); close(stopped) }()
	for deadline := time.Now().Add(5 * time.Second); !n.shutdown.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Stop did not begin")
		}
	}
	close(store.gate)
	<-stopped
	metas, err := n.snapshot.List()
	if err != nil || len(metas) != 0 || store.closed.Load() != 1 {
		t.Fatalf("snapshots %+v, %v, captures closed %d", metas, err, store.closed.Load())
	}
}
