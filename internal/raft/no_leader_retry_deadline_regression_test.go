package raft

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestNoLeaderRetryDeadline(t *testing.T) {
	run := func(ms int) time.Duration {
		var elapsed time.Duration
		synctest.Test(t, func(t *testing.T) {
			n := &Node{nodeID: "f", transport: &testPositiveForwardBudgetSource{}, heartbeatTimeout: 100 * time.Millisecond}
			if ms < 0 {
				n.leaderID = "l"
				ms = 10
			}
			n.state.Store(core.StateFollower)
			start := time.Now()
			_, err := n.sendForward(core.ForwardRequest{}, time.Duration(ms)*time.Millisecond)
			if n.leaderID == "" && !isRaftCode(err, core.ErrNoLeader) || n.leaderID != "" && err != nil {
				t.Fatal(err)
			}
			elapsed = time.Since(start)
		})
		return elapsed
	}
	for _, tc := range []struct {
		input int
		want  time.Duration
	}{
		{-1, 0},
		{10, 10 * time.Millisecond},
		{50, 50 * time.Millisecond},
		{0, 0},
		{73, 73 * time.Millisecond},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
