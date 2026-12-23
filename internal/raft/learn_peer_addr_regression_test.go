package raft

import (
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Regression: a bootstrap node recorded as 0.0.0.0 (written by v0.3.7 and
// older) got no heartbeats once another node led.
func TestVoteRequestsTeachMissingMemberAddress(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tt, err := NewTCPTransport("127.0.0.1:0", "", nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{nodeID: "self", logger: logger, transport: tt, peers: map[string]*Peer{
		"stale": {ID: "stale", Address: "0.0.0.0:7946", Role: core.RoleVoter},
		"known": {ID: "known", Address: "10.0.0.2:7946", Role: core.RoleVoter},
	}}
	tt.RegisterPeer("known", "10.0.0.2:7946")

	n.learnPeerAddr("stale", "0.0.0.0:7946")
	if tt.HasPeer("stale") {
		t.Fatal("learned an address nobody can dial")
	}
	n.learnPeerAddr("stale", "10.0.0.1:7946")
	n.learnPeerAddr("known", "10.9.9.9:7946")
	n.learnPeerAddr("stranger", "10.0.0.3:7946")

	if got := tt.peerAddrs["stale"]; got != "10.0.0.1:7946" {
		t.Errorf("stale member address %q", got)
	}
	if got := tt.peerAddrs["known"]; got != "10.0.0.2:7946" {
		t.Errorf("a known address was overwritten with %q", got)
	}
	if tt.HasPeer("stranger") {
		t.Error("learned the address of a node that is not a member")
	}
}
