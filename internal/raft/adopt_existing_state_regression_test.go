package raft

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type adoptNode struct {
	node   *Node
	store  *InMemoryStorage
	stable *InMemoryStableStore
	log    *InMemoryLogStore
	snaps  *InMemorySnapshotStore
}

func (a *adoptNode) start(t *testing.T, id, addr string, bootstrap bool, join []string) {
	t.Helper()
	cfg := core.RaftConfig{
		NodeID: id, BindAddr: addr, AdvertiseAddr: addr, Region: "default",
		Bootstrap: bootstrap, Join: join, ClusterSecret: "adopt-secret",
		ElectionTimeout:  core.Duration{Duration: 150 * time.Millisecond},
		HeartbeatTimeout: core.Duration{Duration: 50 * time.Millisecond},
		CommitTimeout:    core.Duration{Duration: 20 * time.Millisecond},
		MaxAppendEntries: 64,
	}
	node, err := NewNodeWithStableStore(cfg, a.log, a.stable, a.snaps, NewStorageFSM(a.store), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	transport, err := NewTCPTransport(addr, addr, nil, newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	node.SetTransport(transport)
	if err := node.Start(); err != nil {
		t.Fatal(err)
	}
	a.node = node
	t.Cleanup(func() { _ = node.Stop() })
}

func newAdoptNode(t *testing.T, key, value string) *adoptNode {
	t.Helper()
	a := &adoptNode{store: NewInMemoryStorage(), stable: NewInMemoryStableStore(), log: NewInMemoryLogStore(), snaps: NewInMemorySnapshotStore()}
	if err := a.store.Set(key, []byte(value)); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *adoptNode) value(key string) string {
	v, err := a.store.Get(key)
	if err != nil {
		return ""
	}
	return string(v)
}

// A standalone server that became the first node of a cluster kept its data to
// itself: joining nodes never received it, so it was gone with the next leader.
func TestBootstrapReplicatesDataFromBeforeTheCluster(t *testing.T) {
	// Without --bootstrap a node with no peers also leads on its own
	// (serve --cluster, necropolis.single_node), and others can join it later.
	for name, bootstrap := range map[string]bool{"bootstrap": true, "single node": false} {
		t.Run(name, func(t *testing.T) {
			testFirstNodeReplicatesOldData(t, bootstrap)
		})
	}
}

func testFirstNodeReplicatesOldData(t *testing.T, bootstrap bool) {
	t.Helper()
	first := newAdoptNode(t, "default/souls/old", `"before"`)
	firstAddr := reserveLoopbackAddr(t)
	first.start(t, "first", firstAddr, bootstrap, nil)
	waitUntil(t, 5*time.Second, "the first node to lead", first.node.IsLeader)
	if _, _, _, err := first.node.Apply(core.FSMCommand{Op: core.FSMSet, Key: "default/souls/new", Value: []byte(`"after"`)}, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	// A restart must neither lose data nor adopt a second time.
	if err := first.node.Stop(); err != nil {
		t.Fatal(err)
	}
	first.start(t, "first", firstAddr, bootstrap, nil)
	waitUntil(t, 5*time.Second, "the first node to lead again", first.node.IsLeader)
	if metas, err := first.snaps.List(); err != nil || len(metas) != 1 || metas[0].Index != 1 {
		t.Fatalf("snapshots after the restart: %+v, %v", metas, err)
	}

	second := newAdoptNode(t, "default/souls/own", `"of the joining node"`)
	second.start(t, "second", reserveLoopbackAddr(t), false, []string{firstAddr})
	waitUntil(t, 15*time.Second, "the joining node to hold the cluster's data and only that", func() bool {
		return second.value("default/souls/old") == `"before"` &&
			second.value("default/souls/new") == `"after"` && second.value("default/souls/own") == ""
	})
	if first.value("default/souls/old") != `"before"` || first.value("default/souls/new") != `"after"` {
		t.Error("the first node lost data")
	}
}

// Nodes bootstrapped together must not each invent their own index 1.
func TestBootstrapWithStaticPeersAdoptsNothing(t *testing.T) {
	a := newAdoptNode(t, "k", `"v"`)
	cfg := newTestRaftNodeConfig()
	cfg.Bootstrap = true
	cfg.Peers = []core.RaftPeer{{ID: "other", Address: "127.0.0.1:1", Role: core.RoleVoter}}
	node, err := NewNodeWithStableStore(cfg, a.log, a.stable, a.snaps, NewStorageFSM(a.store), newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := node.adoptExistingState(); err != nil {
		t.Fatal(err)
	}
	if metas, _ := a.snaps.List(); len(metas) != 0 || node.commitIndex != 0 {
		t.Errorf("adopted: %+v, commit %d", metas, node.commitIndex)
	}
}
