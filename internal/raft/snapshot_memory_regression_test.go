package raft

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const (
	memTestKeys  = 4096
	memTestValue = 8 << 10 // 32 MB of state, a 43 MB image
	// memTestAllowed is far below one copy of the image.
	memTestAllowed = 12 << 20
)

func liveHeap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// fileSnapshots keeps one snapshot in a file and records the most memory in
// use while it was written or read.
type fileSnapshots struct {
	t     *testing.T
	dir   string
	meta  *SnapshotMeta
	calls int
	base  int64
	peak  int64
}

func (s *fileSnapshots) measure() {
	if s.calls++; s.calls%100 == 0 {
		s.peak = max(s.peak, liveHeap()-s.base)
	}
}
func (s *fileSnapshots) List() ([]SnapshotMeta, error) {
	if s.meta == nil {
		return nil, nil
	}
	return []SnapshotMeta{*s.meta}, nil
}
func (s *fileSnapshots) Open(string) (SnapshotSource, error) {
	f, err := os.Open(s.dir + "/live")
	return &measuredFile{File: f, s: s}, err
}
func (s *fileSnapshots) Create(_, index, term uint64, _ []byte) (SnapshotSink, error) {
	f, err := os.Create(s.dir + "/pending")
	return &measuredSink{measuredFile{File: f, s: s}, SnapshotMeta{ID: fmt.Sprint(index), Index: index, Term: term}}, err
}

type measuredFile struct {
	*os.File
	s *fileSnapshots
}

func (f *measuredFile) Write(p []byte) (int, error) { f.s.measure(); return f.File.Write(p) }
func (f *measuredFile) Read(p []byte) (int, error)  { f.s.measure(); return f.File.Read(p) }

type measuredSink struct {
	measuredFile
	meta SnapshotMeta
}

func (k *measuredSink) ID() string { return k.meta.ID }
func (k *measuredSink) Cancel() error {
	_ = k.File.Close()
	return os.Remove(k.Name())
}
func (k *measuredSink) Pending() (SnapshotSource, error) {
	f, err := os.Open(k.Name())
	return &measuredFile{File: f, s: k.s}, err
}
func (k *measuredSink) Close() error {
	k.s.meta = &k.meta
	_ = k.File.Close()
	return os.Rename(k.Name(), k.s.dir+"/live")
}

// installTransport hands every chunk to the receiving node.
type installTransport struct {
	Transport
	to *Node
}

func (t *installTransport) SendInstallSnapshot(_ string, req *core.InstallSnapshotRequest) (*core.InstallSnapshotResponse, error) {
	return t.to.handleInstallSnapshot(req), nil
}

func memTestNode(t *testing.T, snapshots SnapshotStore, store Storage) *Node {
	t.Helper()
	n, err := NewNode(newTestRaftNodeConfig(), NewInMemoryLogStore(), snapshots, NewStorageFSM(store), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	n.currentTerm = 2
	return n
}

// Taking a snapshot held several copies of the whole state in memory. Nodes
// with a memory limit were killed, and again after every restart, because the
// snapshot was still due.
func TestSnapshotsAreNotCollectedInMemory(t *testing.T) {
	source := NewInMemoryStorage()
	for i := range memTestKeys {
		_ = source.Set(fmt.Sprintf("ws/judgments/%06d", i), bytes.Repeat([]byte{byte(i)}, memTestValue))
	}
	_ = source.Set("raft/hard_state", []byte("metadata"))

	taken := &fileSnapshots{t: t, dir: t.TempDir()}
	leader := memTestNode(t, taken, source)
	leader.snapshotThreshold = 1
	leader.log = append(leader.log, core.RaftLogEntry{Index: 1, Term: 2, Type: core.LogNoOp}, core.RaftLogEntry{Index: 2, Term: 2, Type: core.LogNoOp})
	leader.commitIndex, leader.lastApplied = 2, 2
	taken.base = liveHeap()
	leader.maybeTakeSnapshot()
	if taken.meta == nil || taken.meta.Index != 2 {
		t.Fatalf("no snapshot was taken: %+v", taken.meta)
	}
	if taken.peak > memTestAllowed {
		t.Errorf("taking the snapshot used %d MB", taken.peak>>20)
	}
	if taken.calls < 100 {
		t.Fatalf("the snapshot was written in %d calls, nothing was measured", taken.calls)
	}

	// The follower has the same data except for a few keys, so what it keeps
	// in memory does not grow either.
	target := NewInMemoryStorage()
	target.data["ws/stale"] = []byte("old")
	received := &fileSnapshots{t: t, dir: t.TempDir()}
	follower := memTestNode(t, received, &discardingStorage{InMemoryStorage: target})
	leader.state.Store(core.StateLeader)
	leader.transport = &installTransport{to: follower}
	peer := &Peer{ID: "follower"}
	taken.calls, taken.peak, taken.base = 0, 0, liveHeap()
	received.base = taken.base
	leader.sendSnapshot(peer)
	if follower.lastApplied != 2 || peer.matchIndex != 2 {
		t.Fatalf("snapshot not installed: applied %d, match %d", follower.lastApplied, peer.matchIndex)
	}
	if peak := max(taken.peak, received.peak); peak > memTestAllowed {
		t.Errorf("sending and installing the snapshot used %d MB", peak>>20)
	}
	if n := follower.fsm.(*StorageFSM).store.(*discardingStorage).sets; n != memTestKeys {
		t.Fatalf("restored %d keys, want %d", n, memTestKeys)
	}
	if _, err := target.Get("ws/stale"); err == nil {
		t.Fatal("a key missing from the snapshot survived")
	}
}

// discardingStorage counts writes instead of keeping them.
type discardingStorage struct {
	*InMemoryStorage
	sets int
}

func (s *discardingStorage) Set(string, []byte) error { s.sets++; return nil }

// Nodes of the previous version write and read images with encoding/json.
func TestSnapshotImageIsTheMapEncoding(t *testing.T) {
	for _, state := range []map[string][]byte{
		{},
		{"a": []byte("1")},
		{"ws/<b>&\"\\ é\u2028": []byte("x"), "a": {}, "b": {0, 255, 1}, "c": bytes.Repeat([]byte("z"), 200000)},
	} {
		store := NewInMemoryStorage()
		for k, v := range state {
			_ = store.Set(k, v)
		}
		want, _ := json.Marshal(state)
		var got bytes.Buffer
		if err := NewStorageFSM(store).WriteSnapshot(&got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("image differs from the map encoding: %.200s, want %.200s", got.Bytes(), want)
		}
		restored := map[string][]byte{}
		if err := readImage(bytes.NewReader(want), func(k string, v []byte) error { restored[k] = v; return nil }); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(restored, state) {
			t.Fatalf("restored %v", restored)
		}
	}
}

func TestDamagedSnapshotIsRefusedBeforeStateChanges(t *testing.T) {
	good := `{"k":"bmV3","l":"bmV3"}`
	for _, image := range []string{"", good[:len(good)-1], good[:14], good + "x", `{"k":5}`, `{"k":"%%"}`, "[]", "null"} {
		store := NewInMemoryStorage()
		_ = store.Set("k", []byte("old"))
		snapshots := &fileSnapshots{t: t, dir: t.TempDir()}
		n := memTestNode(t, snapshots, store)
		resp := n.handleInstallSnapshot(&core.InstallSnapshotRequest{Term: 2, LeaderID: "l", LastIncludedIndex: 3, LastIncludedTerm: 1, Data: []byte(image), Done: true})
		if resp.Success || snapshots.meta != nil || n.lastApplied != 0 {
			t.Fatalf("image %q was accepted", image)
		}
		if v, _ := store.Get("k"); string(v) != "old" {
			t.Fatalf("image %q changed the state to %q", image, v)
		}
		if _, err := os.Stat(snapshots.dir + "/pending"); err == nil {
			t.Fatalf("image %q left its file behind", image)
		}
		if err := n.fsm.Restore([]byte(image)); err == nil {
			t.Fatalf("Restore accepted %q", image)
		}
		if v, _ := store.Get("k"); string(v) != "old" {
			t.Fatalf("Restore of %q changed the state to %q", image, v)
		}
	}
}

// failingSource breaks in the middle of the snapshot.
type failingSource struct{ io.Reader }

func (failingSource) Close() error { return nil }

type failingSnapshots struct{ *fileSnapshots }

func (failingSnapshots) Open(string) (SnapshotSource, error) {
	return failingSource{io.MultiReader(strings.NewReader(strings.Repeat("x", snapshotChunkSize)), brokenReader{})}, nil
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, os.ErrInvalid }

func TestUnreadableSnapshotIsNeverSentAsComplete(t *testing.T) {
	follower := memTestNode(t, &fileSnapshots{t: t, dir: t.TempDir()}, NewInMemoryStorage())
	leader := memTestNode(t, failingSnapshots{&fileSnapshots{t: t, meta: &SnapshotMeta{ID: "5", Index: 5, Term: 1}}}, NewInMemoryStorage())
	leader.state.Store(core.StateLeader)
	leader.transport = &installTransport{to: follower}
	peer := &Peer{ID: "follower"}
	leader.sendSnapshot(peer)
	if peer.matchIndex != 0 || follower.lastApplied != 0 {
		t.Fatalf("a snapshot cut off by a read error was installed: match %d", peer.matchIndex)
	}
}
