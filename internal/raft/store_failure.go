package raft

import (
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// storeFailureLogInterval keeps a node that cannot write from filling its log:
// every heartbeat fails, and the log is often on the same full disk.
const storeFailureLogInterval = 10 * time.Second

// storeFailureFor is how long a refused write says something about the next one.
// Both the leader and applyRetryLoop repeat it more often than that. A write
// that goes through proves nothing: on a full disk a small one may still fit.
const storeFailureFor = 7 * time.Second

type storeFailure struct {
	err error
	at  time.Time
}

func (n *Node) noteStore(err error) error {
	if err != nil {
		n.storeFailure.Store(&storeFailure{err, time.Now()})
	}
	return err
}

// StoreFailure returns why this node cannot store entries at the moment, or
// nil. A change made through it is committed by the others, but this node
// cannot apply it, so whoever waits for that waits in vain.
func (n *Node) StoreFailure() error {
	if f := n.storeFailure.Load(); f != nil && time.Since(f.at) < storeFailureFor {
		return f.err
	}
	return nil
}

func (n *Node) logStoreFailure(msg string, err error) {
	now := time.Now().UnixNano()
	last := n.storeFailureLogged.Load()
	if now-last < int64(storeFailureLogInterval) || !n.storeFailureLogged.CompareAndSwap(last, now) {
		return
	}
	n.logger.Error(msg, "error", err)
}

// yieldOnStoreFailureLocked makes a leader step down when err, from storing an
// entry, means that its storage takes no more writes. Such a leader still
// answered heartbeats, so nobody replaced it while the whole cluster could
// save nothing and send no alerts. It reports whether it stepped down. An entry
// refused for a reason of its own changes nothing. Caller holds n.mu.
func (n *Node) yieldOnStoreFailureLocked(err error) bool {
	if n.state.Load().(core.RaftState) != core.StateLeader || len(n.votingPeers()) == 0 {
		return false
	}
	if !core.IsDiskFull(err) && n.persistHardStateLocked() == nil {
		return false
	}
	n.logger.Error("Stepping down: this server cannot store entries", "term", n.currentTerm, "error", err)
	n.stepDownLocked()
	return true
}
