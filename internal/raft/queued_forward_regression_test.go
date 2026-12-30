package raft

import (
	"net"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Forwards to the leader share one connection. The time a write waited for the
// one before it did not count, so behind a stuck request it outlived its
// timeout by far and was applied long after its caller should have given up.
func TestForwardWaitingItsTurnKeepsItsTimeout(t *testing.T) {
	leader, err := net.Listen("tcp", "127.0.0.1:0") // accepts, never answers
	if err != nil {
		t.Fatal(err)
	}
	defer leader.Close()
	transport, err := NewTCPTransport("127.0.0.1:0", "", nil, newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Stop()
	transport.peerAddrs["leader"] = leader.Addr().String()
	node := &Node{nodeID: "follower", leaderID: "leader", shutdownCh: make(chan struct{})}
	req := core.ForwardRequest{Kind: core.ForwardApply, Command: &core.FSMCommand{Op: core.FSMSet, Key: "k"}}

	stuck := make(chan struct{})
	go func() {
		defer close(stuck)
		_, _ = node.forwardWhileLeader(transport, "leader", req, 3*time.Second)
	}()
	time.Sleep(100 * time.Millisecond)
	started := time.Now()
	if _, err := node.forwardWhileLeader(transport, "leader", req, 300*time.Millisecond); err == nil {
		t.Fatal("the request was answered")
	}
	if took := time.Since(started); took > 1500*time.Millisecond {
		t.Fatalf("a request with 300 ms to live took %v", took)
	}
	<-stuck
}
