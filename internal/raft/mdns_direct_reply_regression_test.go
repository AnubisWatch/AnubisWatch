package raft

import (
	"net"
	"testing"
	"time"
)

func TestMDNSDirectReply(t *testing.T) {
	run := func(port int) bool {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
		msg := "_anubiswatch_|peer|7946|id=peer"
		if port != 0 {
			listen := func() *net.UDPConn {
				c, err := net.ListenUDP("udp4", addr)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			c := listen()
			defer c.Close()
			s := &MDNSServer{conn: listen(), instance: "peer", port: port, txt: []string{"id=peer"}}
			done := make(chan struct{})
			go func() { defer close(done); s.listenAndServe() }()
			defer func() { s.Stop(); <-done }()
			if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := c.WriteToUDP([]byte("_anubiswatch_"), s.conn.LocalAddr().(*net.UDPAddr)); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 1024)
			n, _, err := c.ReadFromUDP(buf)
			if err != nil {
				t.Fatal(err)
			}
			msg = string(buf[:n])
		} else {
			port = 7946
		}
		svc := (&MDNSClient{}).parseResponse(msg, addr)
		return svc != nil && svc.Port == port && svc.Name == "peer" && len(svc.TXT) == 1 && svc.TXT[0] == "id=peer"
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{{0, true}, {7946, true}, {1, true}, {65535, true}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
