package raft

import "testing"

func TestDiscoveryMetadataRefresh(t *testing.T) {
	run := func(region string) string {
		d := &Discovery{nodeID: "self", knownPeers: make(map[string]*DiscoveredPeer), logger: newTestDiscoveryLogger()}
		announce := func(r string) {
			d.handleMDNSDiscovery(&MDNSService{Host: "127.0.0.1", Port: 7946, TXT: []string{"id=p", "region=" + r, "version=v" + r}})
		}
		announce("a")
		announce(region)
		peers := d.GetPeers()
		if len(peers) != 1 {
			t.Fatal(peers)
		}
		return peers[0].Region + "/" + peers[0].Version
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"a", "a/va"},
		{"b", "b/vb"},
		{"c", "c/vc"},
		{"west", "west/vwest"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
