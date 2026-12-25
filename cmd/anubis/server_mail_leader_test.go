package main

import (
	"sync/atomic"
	"testing"
	"time"
)

type electingCluster struct {
	settled atomic.Bool
	leader  bool
}

func (c *electingCluster) HasQuorum() bool { return c.settled.Load() }
func (c *electingCluster) IsLeader() bool  { return c.settled.Load() && c.leader }

func TestLeaderAfterElectionWaitsForTheResult(t *testing.T) {
	for _, wins := range []bool{true, false} {
		c := &electingCluster{leader: wins}
		time.AfterFunc(150*time.Millisecond, func() { c.settled.Store(true) })
		if got := leaderAfterElection(c, 10*time.Second); got != wins {
			t.Errorf("node wins=%v: leaderAfterElection = %v", wins, got)
		}
	}
	start := time.Now()
	if leaderAfterElection(&electingCluster{leader: true}, 200*time.Millisecond) || time.Since(start) > 5*time.Second {
		t.Error("without a leader it must give up after the wait")
	}
}
