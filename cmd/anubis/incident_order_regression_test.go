package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/cluster"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// orderedLog is the cluster's log for incidents: every node applies the same
// writes in the same order, each at its own pace.
type orderedLog struct {
	cmds []core.FSMCommand
}

func (l *orderedLog) stored(t *testing.T) core.Incident {
	t.Helper()
	var incident core.Incident
	if err := json.Unmarshal(l.cmds[len(l.cmds)-1].Value, &incident); err != nil {
		t.Fatal(err)
	}
	return incident
}

type orderedNode struct {
	*alertStorageAdapter
	log     *orderedLog
	alerts  *alert.Manager
	applied int
	queued  []core.FSMCommand // batched writes, not in the log yet
	during  func()            // runs while an operator's write is on its way
}

func (n *orderedNode) command(i *core.Incident) core.FSMCommand {
	data, _ := json.Marshal(i)
	return core.FSMCommand{Op: core.FSMSet, Key: "default/alerts/incidents/" + i.ID, Value: data, Origin: n.work.mgr.NodeID()}
}

func (n *orderedNode) SaveIncident(i *core.Incident) error {
	n.queued = append(n.queued, n.command(i))
	return nil
}

func (n *orderedNode) SaveIncidentDurable(i *core.Incident) error {
	cmd := n.command(i)
	if during := n.during; during != nil {
		n.during = nil
		during()
	}
	n.log.cmds = append(n.log.cmds, cmd)
	return nil
}

func (n *orderedNode) SaveDedupState(string, *core.AlertHistoryEntry) error { return nil }
func (n *orderedNode) DeleteDedupState(string, string) error                { return nil }

func (n *orderedNode) flush() {
	n.log.cmds = append(n.log.cmds, n.queued...)
	n.queued = nil
}

func (n *orderedNode) catchUp() {
	for ; n.applied < len(n.log.cmds); n.applied++ {
		n.work.handleEvent(clusterEvent{cmd: n.log.cmds[n.applied]})
	}
}

// An acknowledgement that crossed the recovery reopened the incident, and an
// event that crossed the acknowledgement took it back: the write that came
// last in the log won, although it was made from an older state.
func TestIncidentNeverGoesBackWhenChangesCross(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	soul := &core.Soul{ID: "s", WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP, Enabled: true}

	setup := func(t *testing.T) (log *orderedLog, owner, other *orderedNode, settle func()) {
		log = &orderedLog{}
		node := func(name string) *orderedNode {
			db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			mgr, err := cluster.NewManager(core.NecropolisConfig{NodeName: name}, db, logger)
			if err != nil {
				t.Fatal(err)
			}
			work := &clusterWork{mgr: mgr, store: db, logger: logger, trigger: make(chan struct{}, 1)}
			n := &orderedNode{alertStorageAdapter: &alertStorageAdapter{store: db, work: work}, log: log}
			n.alerts = alert.NewManager(n, logger)
			work.alerts = n.alerts
			n.alerts.LoadRule(&core.AlertRule{ID: "r", Name: "Down", WorkspaceID: "default", Enabled: true, AutoResolve: true,
				Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}})
			return n
		}
		owner, other = node("jackal-a"), node("jackal-b")
		settle = func() {
			for i := 0; i < 5; i++ {
				owner.flush()
				other.flush()
				owner.catchUp()
				other.catchUp()
			}
			if len(owner.queued)+len(other.queued) > 0 {
				t.Error("the nodes keep writing the incident")
			}
		}
		judge(owner, soul, core.SoulAlive, core.SoulDead, "refused")
		settle()
		if got := other.alerts.ListIncidents(); len(got) != 1 || got[0].Status != core.IncidentOpen {
			t.Fatalf("setup: the other node has %+v", got)
		}
		return log, owner, other, settle
	}
	check := func(t *testing.T, log *orderedLog, want core.IncidentStatus, nodes ...*orderedNode) {
		t.Helper()
		for i, n := range nodes {
			if got := n.alerts.ListIncidents(); len(got) != 1 || got[0].Status != want {
				t.Errorf("node %d has the incident as %s, want %s", i, got[0].Status, want)
			}
		}
		if got := log.stored(t).Status; got != want {
			t.Errorf("stored as %s, want %s", got, want)
		}
	}
	id := func(n *orderedNode) string { return n.alerts.ListIncidents()[0].ID }

	t.Run("control: one after the other", func(t *testing.T) {
		log, owner, other, settle := setup(t)
		if err := other.alerts.AcknowledgeIncident(id(other), "ops", "default"); err != nil {
			t.Fatal(err)
		}
		settle()
		check(t, log, core.IncidentAcked, owner, other)
		judge(owner, soul, core.SoulDead, core.SoulAlive, "ok")
		settle()
		check(t, log, core.IncidentResolved, owner, other)
	})
	t.Run("recovery while the owner's own acknowledgement is written", func(t *testing.T) {
		log, owner, other, settle := setup(t)
		owner.during = func() {
			judge(owner, soul, core.SoulDead, core.SoulAlive, "ok")
			owner.flush()
		}
		_ = owner.alerts.AcknowledgeIncident(id(owner), "ops", "default")
		settle()
		check(t, log, core.IncidentResolved, owner, other)
	})
	t.Run("recovery before another node's acknowledgement", func(t *testing.T) {
		log, owner, other, settle := setup(t)
		judge(owner, soul, core.SoulDead, core.SoulAlive, "ok")
		owner.flush() // in the log, not yet applied on the other node
		_ = other.alerts.AcknowledgeIncident(id(other), "ops", "default")
		settle()
		check(t, log, core.IncidentResolved, owner, other)
	})
	t.Run("event queued before another node's acknowledgement", func(t *testing.T) {
		log, owner, other, settle := setup(t)
		judge(owner, soul, core.SoulDead, core.SoulDead, "timeout")
		if len(owner.queued) != 1 {
			t.Fatalf("setup: %d queued writes, want 1", len(owner.queued))
		}
		if err := other.alerts.AcknowledgeIncident(id(other), "ops", "default"); err != nil {
			t.Fatal(err)
		}
		settle()
		check(t, log, core.IncidentAcked, owner, other)
	})
}

func judge(n *orderedNode, soul *core.Soul, prev, status core.SoulStatus, message string) {
	n.alerts.ProcessJudgment(soul, prev, &core.Judgment{ID: core.GenerateID(), SoulID: soul.ID, WorkspaceID: "default",
		Timestamp: time.Now(), Status: status, Message: message})
}
