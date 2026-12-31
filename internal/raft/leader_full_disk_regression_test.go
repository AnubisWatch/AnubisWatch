package raft

import (
	"errors"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// fullLog and fullStable refuse every write while full is set.
type fullLog struct {
	LogStore
	full *atomic.Bool
}

func (f fullLog) StoreLog(e *core.RaftLogEntry) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.LogStore.StoreLog(e)
}
func (f fullLog) StoreLogs(e []core.RaftLogEntry) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.LogStore.StoreLogs(e)
}

type fullStable struct {
	StableStore
	full *atomic.Bool
}

func (f fullStable) Set(k string, v []byte) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.StableStore.Set(k, v)
}

func fillDisk(n *Node) *atomic.Bool {
	full := &atomic.Bool{}
	n.mu.Lock()
	n.storage, n.stable = fullLog{n.storage, full}, fullStable{n.stable, full}
	n.mu.Unlock()
	full.Store(true)
	return full
}

func set(key string) core.FSMCommand {
	return core.FSMCommand{Op: core.FSMSet, Table: "t", Key: key, Value: []byte("v")}
}

// A leader with a full disk went on answering heartbeats, so nobody replaced
// it, and no server of the cluster could save anything.
func TestLeaderWithAFullDiskIsReplaced(t *testing.T) {
	nodes := startForwardCluster(t, 3, nil)
	leader, follower := waitForForwardLeader(t, nodes)
	full := fillDisk(leader.node)

	if _, _, err := follower.node.ApplyOrForward(set("a"), 8*time.Second); err != nil {
		t.Fatalf("write through a healthy server: %v", err)
	}
	if leader.node.IsLeader() {
		t.Fatal("the server with the full disk still leads")
	}
	term := follower.node.Term()
	time.Sleep(10 * leader.node.electionTimeout)
	if leader.node.IsLeader() || follower.node.Term() != term {
		t.Fatalf("the full server disturbs the others: term %d, was %d", follower.node.Term(), term)
	}
	if leader.node.Leader() == "" {
		t.Fatal("the full server does not know its new leader")
	}
	if !errors.Is(leader.node.StoreFailure(), syscall.ENOSPC) || follower.node.StoreFailure() != nil {
		t.Fatalf("store failure: full %v, healthy %v", leader.node.StoreFailure(), follower.node.StoreFailure())
	}

	full.Store(false)
	if _, _, err := leader.node.ApplyOrForward(set("b"), 8*time.Second); err != nil {
		t.Fatalf("write through the server that has space again: %v", err)
	}
	for _, key := range []string{"a", "b"} {
		if v, err := leader.store.Get(key); err != nil || string(v) != "v" {
			t.Errorf("%s on the server that was full: %q, %v", key, v, err)
		}
	}
}

// Control: an entry refused for its own sake costs nobody the leadership.
func TestRefusedEntryKeepsTheLeader(t *testing.T) {
	nodes := startForwardCluster(t, 3, nil)
	leader, _ := waitForForwardLeader(t, nodes)
	leader.node.mu.Lock()
	yielded := leader.node.yieldOnStoreFailureLocked(errors.New("record too large"))
	leader.node.mu.Unlock()
	if yielded || !leader.node.IsLeader() {
		t.Fatal("leader stepped down for one refused entry")
	}
}

// A term that is not stored yet may be followed, but nothing may be promised
// in it: no vote and no entry before the term is on disk.
func TestUnsavedTermPromisesNothing(t *testing.T) {
	log, stable := NewInMemoryLogStore(), NewInMemoryStableStore()
	n, err := NewNodeWithStableStore(core.RaftConfig{NodeID: "a", BindAddr: "127.0.0.1:0",
		Peers: []core.RaftPeer{{ID: "b", Address: "127.0.0.1:1", Role: core.RoleVoter}, {ID: "c", Address: "127.0.0.1:2", Role: core.RoleVoter}}},
		log, stable, NewInMemorySnapshotStore(), NewStorageFSM(NewInMemoryStorage()), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	// Only the hard state is refused, so what is stored shows the order.
	full := &atomic.Bool{}
	n.stable = fullStable{n.stable, full}
	full.Store(true)
	entries := &core.AppendEntriesRequest{Term: 7, LeaderID: "b", Entries: []core.RaftLogEntry{{Index: 1, Term: 7, Type: core.LogNoOp}}}

	if resp := n.handleAppendEntries(&core.AppendEntriesRequest{Term: 7, LeaderID: "b"}); !resp.Success || n.Leader() != "b" {
		t.Fatalf("heartbeat of the new leader: %+v, leader %q", resp, n.Leader())
	}
	if resp := n.handleRequestVote(&core.RequestVoteRequest{Term: 8, CandidateID: "c"}); resp.VoteGranted {
		t.Error("granted a vote that is not stored")
	}
	entries.Term = 8
	if resp := n.handleAppendEntries(entries); resp.Success {
		t.Error("acknowledged an entry in a term that is not stored")
	}
	if last, _ := log.LastIndex(); last != 0 {
		t.Errorf("stored entry %d before its term", last)
	}

	full.Store(false)
	if resp := n.handleAppendEntries(entries); !resp.Success || n.termUnsaved {
		t.Fatalf("with space again: %+v, term unsaved %v", resp, n.termUnsaved)
	}
}
