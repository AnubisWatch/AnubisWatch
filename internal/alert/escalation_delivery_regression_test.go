package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// withEscalation gives the node's rule the stages and opens an incident that
// is due for the first one.
func withEscalation(m *Manager, stages ...core.EscalationStage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"},
		Escalation: &core.EscalationPolicy{Stages: stages}}
	m.incidents["i"] = &core.Incident{ID: "i", RuleID: "r", SoulID: "s", SoulName: "s", WorkspaceID: "default",
		Status: core.IncidentOpen, StartedAt: time.Now().Add(-time.Hour)}
}

func stage(channels ...string) core.EscalationStage {
	return core.EscalationStage{Wait: core.Duration{Duration: time.Minute}, Channels: channels}
}

func (m *Manager) levelOf(id string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.incidents[id].EscalationLevel
}

func escalationNode(t *testing.T, r *receiver, owns bool, channels ...string) *retryNode {
	t.Helper()
	return newRetryNode(t, &sharedDeliveries{items: map[string][]byte{}}, r, afterOneFailure, owns, channels...)
}

// An escalation its channel did not accept counted as told.
func TestEscalationReachesAChannelThatComesBack(t *testing.T) {
	t.Run("cluster", func(t *testing.T) {
		r := newReceiver()
		n := escalationNode(t, r, true, "boss")
		withEscalation(n.Manager, stage("boss"))
		r.set("boss", true)
		n.checkEscalations()
		n.retry()
		r.set("boss", false)
		n.retry()
		wantReceived(t, r, "boss", "s dead")
		n.checkEscalations()
		n.retry()
		wantReceived(t, r, "boss", "s dead")
	})
	t.Run("single server, also after a restart", func(t *testing.T) {
		db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		r := newReceiver()
		boot := func() *Manager {
			m := NewManager(nil, newTestLogger())
			m.SetDeliveryOutbox(db)
			m.dispatchers[core.ChannelWebHook] = r
			m.channels["boss"] = &core.AlertChannel{ID: "boss", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
			return m
		}
		r.set("boss", true)
		m := boot()
		withEscalation(m, stage("boss"))
		m.checkEscalations()
		m.flushOutbox()
		if m.levelOf("i") != 1 {
			t.Fatal("the stage was not recorded")
		}
		if stored, err := db.GetIncident("i"); err != nil || stored.EscalationLevel != 1 {
			t.Fatalf("stored incident = %+v, %v", stored, err)
		}
		r.set("boss", false)
		items, err := db.ListPendingAlertDeliveries("default")
		if err != nil || len(items) != 1 {
			t.Fatalf("pending = %v, %v", items, err)
		}
		items[0].NextAttempt = time.Time{}
		if err := db.SavePendingAlertDelivery(&items[0]); err != nil {
			t.Fatal(err)
		}
		boot().flushOutbox()
		wantReceived(t, r, "boss", "s dead")
	})
}

// Every node holds every incident, and each one escalated it.
func TestClusterEscalatesOnTheOwnerOnly(t *testing.T) {
	r := newReceiver()
	for _, owns := range []bool{false, true, false} {
		n := escalationNode(t, r, owns, "boss")
		withEscalation(n.Manager, stage("boss"))
		n.checkEscalations()
		n.retry()
	}
	wantReceived(t, r, "boss", "s dead")
}

// A stage whose channel is gone must not stop the ones after it.
func TestEscalationPassesAStageWithoutChannel(t *testing.T) {
	r := newReceiver()
	n := escalationNode(t, r, true, "boss")
	withEscalation(n.Manager, stage("deleted"), stage("boss"))
	n.checkEscalations()
	n.retry()
	if n.levelOf("i") != 1 || len(r.received("boss")) != 0 {
		t.Fatalf("level %d, received %v; the next stage still has to wait its time", n.levelOf("i"), r.received("boss"))
	}
	n.mu.Lock()
	earlier := time.Now().Add(-2 * time.Minute)
	n.incidents["i"].LastEscalatedAt = &earlier
	n.mu.Unlock()
	n.checkEscalations()
	n.retry()
	wantReceived(t, r, "boss", "s dead")
}

// Nobody has to be woken for an incident that was dealt with meanwhile.
func TestWaitingEscalationIsDroppedOnceHandled(t *testing.T) {
	untilResolved := stage("boss")
	untilResolved.Condition = "not_resolved"
	cases := []struct {
		name   string
		stage  core.EscalationStage
		handle func(*Manager) error
		want   []string
	}{
		{"resolved", untilResolved, func(m *Manager) error { return m.ResolveIncident("i", "u", "default") }, nil},
		{"acknowledged", stage("boss"), func(m *Manager) error { return m.AcknowledgeIncident("i", "u", "default") }, nil},
		{"acknowledged, but told until resolved", untilResolved, func(m *Manager) error { return m.AcknowledgeIncident("i", "u", "default") }, []string{"s dead"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newReceiver()
			n := escalationNode(t, r, true, "boss")
			withEscalation(n.Manager, tc.stage)
			r.set("boss", true)
			n.checkEscalations()
			n.retry()
			if err := tc.handle(n.Manager); err != nil {
				t.Fatal(err)
			}
			r.set("boss", false)
			n.retry()
			wantReceived(t, r, "boss", tc.want...)
			if left := n.ChannelDeliveries("default"); len(left) != 0 {
				t.Fatalf("still pending: %v", left)
			}
		})
	}
}

// A record of the incident written elsewhere before the escalation must not
// make it start over.
func TestEscalationLevelNeverGoesBack(t *testing.T) {
	r := newReceiver()
	n := escalationNode(t, r, true, "boss")
	withEscalation(n.Manager, stage("boss"))
	n.mu.RLock()
	before := *n.incidents["i"]
	n.mu.RUnlock()
	n.checkEscalations()
	n.LoadIncident(&before)
	if n.levelOf("i") != 1 {
		t.Fatalf("level = %d after an older record arrived", n.levelOf("i"))
	}
	n.checkEscalations()
	n.retry()
	wantReceived(t, r, "boss", "s dead")
}
