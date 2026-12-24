package raft

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// silentProxy relays to a node until it is silenced. After that it keeps every
// connection open, accepts new ones and answers nothing, like a server that
// lost its network or power: nobody gets a reset.
type silentProxy struct {
	listener net.Listener
	silent   atomic.Bool
	mu       sync.Mutex
	conns    []net.Conn
}

func newSilentProxy(t *testing.T, target func() string) *silentProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &silentProxy{listener: l}
	keep := func(c net.Conn) {
		p.mu.Lock()
		p.conns = append(p.conns, c)
		p.mu.Unlock()
	}
	relay := func(dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if p.silent.Load() {
				return
			}
			if err != nil {
				dst.Close()
				return
			}
			if _, err := dst.Write(buf[:n]); err != nil {
				src.Close()
				return
			}
		}
	}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			keep(in)
			if p.silent.Load() {
				continue
			}
			out, err := net.Dial("tcp", target())
			if err != nil {
				in.Close()
				continue
			}
			keep(out)
			go relay(out, in)
			go relay(in, out)
		}
	}()
	t.Cleanup(func() {
		l.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, c := range p.conns {
			c.Close()
		}
	})
	return p
}

// A follower waited for the answer of a leader that had vanished until the
// request's own timeout, although a new leader had long been elected. Requests
// to one leader share a connection, so an authentication read barrier could
// also wait behind a write's 30 seconds: 4 of 27 leader cuts stopped the API
// for 17-40 s, the others for 7 s, with elections that took under 2 s.
func TestForwardLeavesAVanishedLeader(t *testing.T) {
	nodes := startForwardCluster(t, 3, nil)
	leader, follower := waitForForwardLeader(t, nodes)

	// Route the follower's requests to the leader through the proxy.
	proxy := newSilentProxy(t, func() string { return leader.transport.listener.Addr().String() })
	leaderID := leader.node.nodeID
	if err := follower.transport.AddPeerConnection(leaderID, proxy.listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := follower.node.ApplyOrForward(core.FSMCommand{Op: core.FSMSet, Key: "before", Value: []byte("v")}, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	proxy.silent.Store(true)
	type result struct {
		name    string
		err     error
		elapsed time.Duration
	}
	results := make(chan result, 3)
	start := time.Now()
	for _, key := range []string{"first", "second"} {
		go func() {
			_, _, err := follower.node.ApplyOrForward(core.FSMCommand{Op: core.FSMSet, Key: key, Value: []byte("v")}, 30*time.Second)
			results <- result{"write " + key, err, time.Since(start)}
		}()
	}
	time.Sleep(50 * time.Millisecond) // the barrier queues behind the writes
	go func() {
		_, err := follower.node.ReadBarrierOrForward(5 * time.Second)
		results <- result{"read barrier", err, time.Since(start)}
	}()
	if err := leader.node.Stop(); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		select {
		case r := <-results:
			if r.err != nil {
				t.Errorf("%s after %v: %v", r.name, r.elapsed, r.err)
			}
			t.Logf("%s: %v", r.name, r.elapsed)
		case <-time.After(4 * time.Second):
			t.Fatalf("still waiting for the vanished leader after %v; the node now follows %q", time.Since(start), follower.node.Leader())
		}
	}
}
