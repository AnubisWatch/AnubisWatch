package raft

import (
	"net"
	"testing"
)

func TestMDNSPortRange(t *testing.T) {
	run := func(port string) int {
		svc := (&MDNSClient{}).parseResponse("_anubiswatch_|peer|"+port+"|id=peer", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if svc == nil {
			t.Fatal("missing service")
		}
		return svc.Port
	}
	for _, tc := range []struct {
		port string
		want int
	}{
		{"7000", 7000},
		{"65536", 7946},
		{"-1", 7946},
		{"7000bad", 7946},
		{"65535", 65535},
		{"0", 7946},
	} {
		if got := run(tc.port); got != tc.want {
			t.Errorf("parseResponse case %+v returned %v", tc, got)
		}
	}
}
