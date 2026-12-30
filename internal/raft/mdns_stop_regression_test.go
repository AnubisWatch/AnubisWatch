package raft

import "testing"

func TestMDNSAfterStop(t *testing.T) {
	run := func(stop, seed bool) string {
		d := regressionGossipLifecycleDiscovery(t, newTestDiscoveryLogger())
		if seed {
			d.knownPeers["p"] = &DiscoveredPeer{ID: "p", Address: "old"}
		}
		svc := &MDNSService{Host: "127.0.0.1", Port: 7001, TXT: mdnsTXTRecords("p", "r", "1", d.clusterSecret)}
		ready, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			close(ready)
			<-release
			d.handleMDNSDiscovery(svc)
		}()
		<-ready
		if stop {
			if err := d.Stop(); err != nil {
				t.Fatal(err)
			}
		}
		close(release)
		<-done
		return regressionGossipLifecycleSnapshot(d)["p"].Address
	}
	for _, tc := range []struct {
		stop, seed bool
		want       string
	}{
		{false, false, "127.0.0.1:7001"},
		{true, false, ""},
		{true, true, "old"},
		{false, true, "127.0.0.1:7001"},
	} {
		if got := run(tc.stop, tc.seed); got != tc.want {
			t.Errorf("handleMDNSDiscovery case %+v returned %v", tc, got)
		}
	}
}
