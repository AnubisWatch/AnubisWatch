package api

import (
	"io"
	"log/slog"
	"sync"
	"testing"
)

func TestWebSocketReserveConnectionCountsFirstConnection(t *testing.T) {
	ws := NewWebSocketServer(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil)
	ws.maxConnsPerIP = 3

	for i := 0; i < 3; i++ {
		if !ws.reserveConnection("203.0.113.10") {
			t.Fatalf("expected connection %d within limit to be accepted", i+1)
		}
	}
	if ws.reserveConnection("203.0.113.10") {
		t.Fatal("expected 4th concurrent connection to exceed maxConnsPerIP=3")
	}
	ws.decrementConnectionCount("203.0.113.10")
	if !ws.reserveConnection("203.0.113.10") {
		t.Fatal("expected slot release to allow one new connection")
	}
}

func TestWebSocketBroadcastClusterEventSafeAfterStop(t *testing.T) {
	ws := NewWebSocketServer(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil)
	ws.Start()

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			for j := 0; j < 20; j++ {
				ws.BroadcastClusterEvent("jackal.joined", map[string]int{"id": id, "j": j})
			}
		}(i)
	}
	close(start)
	ws.Stop()
	wg.Wait()

	ws.BroadcastClusterEvent("raft.leader_change", map[string]string{"leader_id": "n2"})
}
