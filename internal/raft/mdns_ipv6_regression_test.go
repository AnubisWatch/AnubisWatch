package raft

import "testing"

func TestMDNSIPv6Endpoint(t *testing.T) {
	run := func(host string) string {
		d := regressionGossipLifecycleDiscovery(t, newTestDiscoveryLogger())
		d.handleMDNSDiscovery(&MDNSService{Host: host, Port: 7001, TXT: mdnsTXTRecords("p", "r", "1", d.clusterSecret)})
		return regressionGossipLifecycleSnapshot(d)["p"].Address
	}
	for _, tc := range []struct {
		host string
		want string
	}{
		{"127.0.0.1", "127.0.0.1:7001"},
		{"::1", "[::1]:7001"},
		{"2001:db8::1", "[2001:db8::1]:7001"},
		{"peer.invalid", "peer.invalid:7001"},
	} {
		if got := run(tc.host); got != tc.want {
			t.Errorf("handleMDNSDiscovery case %+v returned %v", tc, got)
		}
	}
}
