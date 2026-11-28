package probe

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// agentStore adds sample state to the heartbeat store stand-in.
type agentStore struct {
	*hbStore
	agents map[string]*core.AgentState
}

func (s *agentStore) GetAgentState(_ context.Context, _, soulID string) (*core.AgentState, error) {
	return s.agents[soulID], nil
}

func TestAgentSampleBreachJudgesDegradedThenDead(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	store := &agentStore{hbStore: newHBStore(), agents: map[string]*core.AgentState{}}
	c := NewHeartbeatChecker(store)
	c.SetClock(clock.Now)

	cfg := core.AgentConfig{Disk: core.AgentThreshold{Warn: 80, Crit: 95}}
	soul := &core.Soul{ID: "host-1", Type: core.CheckHeartbeat, Weight: core.Duration{Duration: 15 * time.Second}, Agent: &cfg}

	push := func(diskUsed uint64) *core.Judgment {
		t.Helper()
		clock.Advance(15 * time.Second)
		st := store.agents[soul.ID]
		if st == nil {
			st = &core.AgentState{SoulID: soul.ID}
			store.agents[soul.ID] = st
		}
		st.Apply(cfg, core.AgentSample{Disks: []core.AgentDisk{{Mount: "/", Used: diskUsed, Total: 100}}}, clock.Now())
		store.ping(soul.ID, core.HeartbeatSuccess, clock.Now(), "")
		j, err := c.Judge(context.Background(), soul)
		if err != nil {
			t.Fatalf("judge: %v", err)
		}
		return j
	}

	j := push(40)
	if j.Status != core.SoulAlive || j.Message != "agent sample received" {
		t.Fatalf("healthy sample: %s %q", j.Status, j.Message)
	}
	if h := j.Details.Host; h == nil || len(h.Disks) != 1 || h.Disks[0].Mount != "/" || h.Disks[0].Percent != 40 {
		t.Fatalf("the judgment must carry the host reading for history: %+v", j.Details.Host)
	}
	if j := push(85); j.Details.Host == nil || j.Status != core.SoulDegraded || !strings.Contains(j.Message, "disk / at 85.0%") {
		t.Fatalf("warn sample: %s %q", j.Status, j.Message)
	}
	if j := push(97); j.Status != core.SoulDead || !strings.Contains(j.Message, "crit at 95%") {
		t.Fatalf("crit sample: %s %q", j.Status, j.Message)
	}
	if j := push(30); j.Status != core.SoulAlive {
		t.Fatalf("recovered sample: %s %q", j.Status, j.Message)
	}
}

func TestAgentSilenceStillJudgesDead(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	store := &agentStore{hbStore: newHBStore(), agents: map[string]*core.AgentState{}}
	c := NewHeartbeatChecker(store)
	c.SetClock(clock.Now)
	soul := &core.Soul{ID: "host-2", Type: core.CheckHeartbeat, Weight: core.Duration{Duration: 15 * time.Second}, Agent: &core.AgentConfig{}}

	store.ping(soul.ID, core.HeartbeatSuccess, clock.Now(), "")
	if _, err := c.Judge(context.Background(), soul); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	j, err := c.Judge(context.Background(), soul)
	if err != nil || j.Status != core.SoulDead || !strings.Contains(j.Message, "no heartbeat ping since") {
		t.Fatalf("a silent agent is dead: %v %+v", err, j)
	}
}

func TestAgentWithoutSampleStateStaysAlive(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	store := &agentStore{hbStore: newHBStore(), agents: map[string]*core.AgentState{}}
	c := NewHeartbeatChecker(store)
	c.SetClock(clock.Now)
	soul := &core.Soul{ID: "host-3", Type: core.CheckHeartbeat, Agent: &core.AgentConfig{CPU: core.AgentThreshold{Crit: 1}}}
	store.ping(soul.ID, core.HeartbeatSuccess, clock.Now(), "")
	j, err := c.Judge(context.Background(), soul)
	if err != nil || j.Status != core.SoulAlive {
		t.Fatalf("missing sample state must not page: %v %+v", err, j)
	}
}
