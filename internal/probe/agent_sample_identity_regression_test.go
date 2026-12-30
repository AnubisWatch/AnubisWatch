package probe

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAgentSampleIdentity(t *testing.T) {
	run := func(offset int) bool {
		at := time.Unix(1700000000, 0)
		s := heartbeatSoul(at)
		s.Agent = &core.AgentConfig{CPU: core.AgentThreshold{Crit: 90}}
		st := &core.AgentState{}
		st.Apply(*s.Agent, core.AgentSample{CPUPercent: 98}, at.Add(time.Duration(offset)*time.Second))
		store := &agentStore{hbStore: newHBStore(), agents: map[string]*core.AgentState{s.ID: st}}
		store.ping(s.ID, core.HeartbeatSuccess, at, "")
		c := NewHeartbeatChecker(store)
		c.SetClock(func() time.Time { return at.Add(time.Minute) })
		j, err := c.Judge(context.Background(), s)
		if err != nil || j == nil {
			t.Fatal(err)
		}
		if offset == 0 {
			return j.Status == core.SoulDead && j.Details.Host != nil
		}
		return j.Status != core.SoulAlive || j.Details.Host != nil
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{0, true},
		{1, false},
		{-1, false},
		{30, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
