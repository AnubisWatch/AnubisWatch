package raft

import (
	"testing"
	"time"
)

func TestPeerAckIgnoresDelayedOlderTerm(t *testing.T) {
	p := &Peer{}
	n := &Node{peers: map[string]*Peer{"p": p}}
	at := time.Unix(100, 0)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-release
		n.markPeerAck("p", 3, at.Add(-time.Second))
	}()
	n.markPeerAck("p", 4, at)
	close(release)
	<-done
	if p.ackTerm != 4 || !p.ackSentAt.Equal(at) {
		t.Fatalf("ack regressed to term %d at %v", p.ackTerm, p.ackSentAt)
	}
}
