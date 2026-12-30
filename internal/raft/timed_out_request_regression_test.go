//go:build linux

package raft

import (
	"context"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A forwarded write that timed out was reported as failed, yet the operating
// system went on delivering it: a leader reachable again ran it later, after
// newer writes, and brought old values back.
func TestTimedOutRequestIsNotDeliveredLater(t *testing.T) {
	// The leader's side takes little of the request before it reads.
	small := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		return c.Control(func(fd uintptr) { _ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4096) })
	}}
	leader, err := small.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer leader.Close()
	transport, err := NewTCPTransport("127.0.0.1:0", "", nil, newTestRaftLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Stop()
	transport.peerAddrs["leader"] = leader.Addr().String()

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := leader.Accept()
		if err != nil {
			return
		}
		accepted <- conn
	}()
	// Room for the whole request on this side, so that sending it succeeds and
	// only the answer is missing.
	raw, err := net.Dial("tcp", leader.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.(*net.TCPConn).SetWriteBuffer(1 << 20)
	transport.connections["leader"+forwardPoolSuffix] = raw

	value := []byte(strings.Repeat("x", 60<<10))
	_, err = transport.SendForward(context.Background(), "leader", &core.ForwardRequest{
		Kind: core.ForwardApply, Command: &core.FSMCommand{Op: core.FSMSet, Key: "k", Value: value},
	}, 300*time.Millisecond)
	if err == nil {
		t.Fatal("the request was answered")
	}
	conn := <-accepted
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, err := io.Copy(io.Discard, conn)
	if got >= int64(len(value)) {
		t.Fatalf("the leader received the whole request (%d bytes, %v) after it had failed", got, err)
	}
}
