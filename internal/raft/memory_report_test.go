package raft

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Every node, not only the leader, can tell how much memory each node uses.
func TestEveryNodeKnowsTheMemoryOfAll(t *testing.T) {
	nodes := startForwardCluster(t, 3, nil)
	leader, _ := waitForForwardLeader(t, nodes)
	deadline := time.Now().Add(10 * time.Second)
	for _, n := range nodes {
		for {
			all := n.node.MemoryByNode()
			known := 0
			for _, m := range all {
				if m.UsedBytes > 0 {
					known++
				}
			}
			if known == 3 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s knows %v", n.node.nodeID, all)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// A node of an older version answers without the field, and an older leader
	// sends none: their numbers are missing, not zero or outdated.
	peer := nodes[0].node
	if peer == leader.node {
		peer = nodes[1].node
	}
	n := &Node{nodeID: "self", memoryUsage: func() core.NodeMemory { return core.NodeMemory{UsedBytes: 5, LimitBytes: 10} },
		peers: map[string]*Peer{peer.nodeID: {ID: peer.nodeID}}}
	n.state.Store(core.StateLeader)
	n.notePeerMemory(peer.nodeID, &core.AppendEntriesResponse{Memory: &core.NodeMemory{UsedBytes: 7}})
	if got := n.MemoryByNode(); len(got) != 2 || got[peer.nodeID].UsedBytes != 7 || got["self"].UsedBytes != 5 {
		t.Fatalf("leader knows %v", got)
	}
	n.notePeerMemory(peer.nodeID, nil)
	n.notePeerMemory(peer.nodeID, &core.AppendEntriesResponse{})
	if got := n.MemoryByNode(); len(got) != 1 {
		t.Fatalf("leader knows %v after an answer without memory", got)
	}
	n.state.Store(core.StateFollower)
	n.noteClusterMemory(map[string]core.NodeMemory{"other": {UsedBytes: 1}})
	n.noteClusterMemory(nil)
	if got := n.MemoryByNode(); len(got) != 1 || got["self"].LimitBytes != 10 {
		t.Fatalf("follower of an older leader knows %v", got)
	}
}
