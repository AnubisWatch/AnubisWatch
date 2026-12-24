package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAutoResolveQueuesOneRecoveryPerIncident(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	rule := &core.AlertRule{
		ID: "r", Name: "down", Enabled: true, AutoResolve: true,
		Scope: core.RuleScope{Type: "all"}, Channels: []string{"ch"},
		Cooldown:   core.Duration{Duration: time.Hour},
		Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}},
	}
	if err := m.RegisterRule(rule); err != nil {
		t.Fatal(err)
	}
	soul := &core.Soul{ID: "s", Name: "api", WorkspaceID: "default"}
	for cycle := 0; cycle < 2; cycle++ {
		m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead, Message: "down"})
		// The second outage falls inside the cooldown of the first.
		if down := drainQueue(m); len(down) != 1 || down[0].Status != core.SoulDead {
			t.Fatalf("cycle %d: expected one down event, got %+v", cycle, down)
		}
		m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead, Message: "still down"})
		if events := drainQueue(m); len(events) != 0 {
			t.Fatalf("cycle %d: repeated inside the cooldown: %+v", cycle, events)
		}
		m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive, Message: "healthy"})
		events := drainQueue(m)
		if len(events) != 1 || events[0].Status != core.SoulAlive || events[0].RuleID != rule.ID || events[0].Severity != core.SeverityInfo {
			t.Fatalf("cycle %d: expected one recovery event, got %+v", cycle, events)
		}
		if len(m.ListActiveIncidents()) != 0 {
			t.Fatal("incident still open after recovery")
		}
		m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulAlive, Message: "healthy"})
		if events := drainQueue(m); len(events) != 0 {
			t.Fatalf("repeated healthy check sent another recovery: %+v", events)
		}
	}
}

func TestRecoveryDoesNotNotifyWhenAutoResolveDisabled(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	rule := &core.AlertRule{ID: "r", Name: "down", Enabled: true,
		Scope: core.RuleScope{Type: "all"}, Channels: []string{"ch"},
		Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	if err := m.RegisterRule(rule); err != nil {
		t.Fatal(err)
	}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	drainQueue(m)
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
	if events := drainQueue(m); len(events) != 0 || len(m.ListActiveIncidents()) != 1 {
		t.Fatalf("auto resolve disabled: events=%+v active incidents=%d", events, len(m.ListActiveIncidents()))
	}
}
