package raft

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestStopPeerExpiry(t *testing.T) {
	run := func(mode string) int {
		d, err := NewDiscovery(core.RaftConfig{NodeID: "local", ClusterSecret: "test-fixture"}, newTestDiscoveryLogger())
		if err != nil {
			t.Fatal(err)
		}
		defer d.Stop()
		p := &DiscoveredPeer{ID: "p", LastSeen: time.Now().Add(-time.Hour), IsStatic: mode == "static"}
		if mode == "fresh" {
			p.LastSeen = time.Now()
		}
		d.knownPeers[p.ID] = p
		ready, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			close(ready)
			<-release
			d.checkPeerHealth()
		}()
		<-ready
		if mode == "stopped" {
			if err := d.Stop(); err != nil {
				t.Fatal(err)
			}
		}
		close(release)
		<-done
		return len(d.GetPeers())
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"active", 0},
		{"stopped", 1},
		{"static", 1},
		{"fresh", 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
