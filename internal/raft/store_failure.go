package raft

import (
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// storeFailureLogInterval keeps a node that cannot write from filling its log:
// every heartbeat fails, and the log is often on the same full disk.
const storeFailureLogInterval = 10 * time.Second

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
