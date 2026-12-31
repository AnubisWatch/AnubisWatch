package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/cluster"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// lostAnswerStorage loses the leader's answer to every write. The write takes
// effect all the same: before the caller hears of the failure, or after.
type lostAnswerStorage struct {
	*alertStorageAdapter
	lost  bool
	early bool
	apply func(core.FSMCommand)
	late  []core.FSMCommand
}

func (s *lostAnswerStorage) write(op core.FSMOp, key string, value any) error {
	if !s.lost {
		return nil
	}
	data, _ := json.Marshal(value)
	cmd := core.FSMCommand{Op: op, Key: "default/alerts/" + key, Value: data, Origin: s.work.mgr.NodeID()}
	if s.early {
		s.apply(cmd)
	} else {
		s.late = append(s.late, cmd)
	}
	return &core.RaftError{Code: core.ErrLeadershipLost, Message: "leadership lost"}
}

func (s *lostAnswerStorage) SaveChannel(ch *core.AlertChannel) error {
	return s.write(core.FSMSet, "channels/"+ch.ID, ch)
}
func (s *lostAnswerStorage) SaveRule(r *core.AlertRule) error {
	return s.write(core.FSMSet, "rules/"+r.ID, r)
}
func (s *lostAnswerStorage) SaveIncidentDurable(i *core.Incident) error {
	return s.write(core.FSMSet, "incidents/"+i.ID, i)
}
func (s *lostAnswerStorage) DeleteChannel(id, _ string) error {
	return s.write(core.FSMDelete, "channels/"+id, nil)
}
func (s *lostAnswerStorage) DeleteRule(id, _ string) error {
	return s.write(core.FSMDelete, "rules/"+id, nil)
}

// The node that took a rule or channel change whose answer was lost kept the
// old state for good, while the others followed the change. Its list did not
// show a rule that existed, so creating it again made two and every alert was
// sent twice; a rule deleted this way went on alerting from this node.
func TestChangeWithALostAnswerReachesTheNodeThatTookIt(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mgr, err := cluster.NewManager(core.NecropolisConfig{NodeName: "jackal-0"}, db, logger)
	if err != nil {
		t.Fatal(err)
	}
	for _, early := range []bool{true, false} {
		work := &clusterWork{mgr: mgr, store: db, logger: logger, trigger: make(chan struct{}, 1)}
		store := &lostAnswerStorage{alertStorageAdapter: &alertStorageAdapter{store: db, work: work}, early: early,
			apply: func(cmd core.FSMCommand) { work.handleEvent(clusterEvent{cmd: cmd}) }}
		m := alert.NewManager(store, logger)
		work.alerts = m
		settle := func() {
			for _, cmd := range store.late {
				store.apply(cmd)
			}
			store.late = nil
		}
		channel := func(name string) *core.AlertChannel {
			return &core.AlertChannel{ID: "c", Name: name, WorkspaceID: "default", Type: core.ChannelWebHook, Enabled: true, Config: map[string]any{"url": "https://example.com/"}}
		}
		rule := func(name string) *core.AlertRule {
			return &core.AlertRule{ID: "r", Name: name, WorkspaceID: "default", Enabled: true, Channels: []string{"c"},
				Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
		}
		state := func() [2]string {
			var names [2]string
			if ch, err := m.GetChannel("c"); err == nil {
				names[0] = ch.Name
			}
			if r, err := m.GetRule("r"); err == nil {
				names[1] = r.Name
			}
			return names
		}
		check := func(step, want string) {
			t.Helper()
			if got := state(); got != [2]string{want, want} {
				t.Errorf("early=%v, %s: channel and rule are %q, want %q", early, step, got, want)
			}
		}

		// Control: a confirmed write is there at once.
		if err := m.RegisterChannel(channel("first")); err != nil {
			t.Fatal(err)
		}
		if err := m.RegisterRule(rule("first")); err != nil {
			t.Fatal(err)
		}
		check("confirmed", "first")

		store.lost = true
		fails := func(err error) {
			t.Helper()
			if !core.WriteOutcomeUnknown(err) {
				t.Fatalf("error = %v, want an unknown outcome", err)
			}
		}
		fails(m.RegisterChannel(channel("second")))
		fails(m.RegisterRule(rule("second")))
		if !early {
			check("changed, not yet committed", "first")
		}
		settle()
		check("changed", "second")

		fails(m.DeleteRule("r"))
		fails(m.DeleteChannel("c"))
		settle()
		check("deleted", "")

		fails(m.RegisterChannel(channel("new")))
		fails(m.RegisterRule(rule("new")))
		settle()
		check("created", "new")
	}
}

// An acknowledgement or resolution whose answer was lost stayed unknown to the
// node that took it: there the incident was open, elsewhere it was closed.
func TestIncidentChangeWithALostAnswerReachesTheNodeThatTookIt(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mgr, err := cluster.NewManager(core.NecropolisConfig{NodeName: "jackal-0"}, db, logger)
	if err != nil {
		t.Fatal(err)
	}
	for _, early := range []bool{true, false} {
		work := &clusterWork{mgr: mgr, store: db, logger: logger, trigger: make(chan struct{}, 1)}
		store := &lostAnswerStorage{alertStorageAdapter: &alertStorageAdapter{store: db, work: work}, early: early, lost: true,
			apply: func(cmd core.FSMCommand) { work.handleEvent(clusterEvent{cmd: cmd}) }}
		m := alert.NewManager(store, logger)
		work.alerts = m
		m.LoadIncident(&core.Incident{ID: "i", WorkspaceID: "default", Status: core.IncidentOpen,
			Events: []core.AlertEvent{{ID: "e"}}})
		var older []core.FSMCommand
		check := func(want core.IncidentStatus) {
			t.Helper()
			got := m.ListIncidents()
			if len(got) != 1 || got[0].Status != want || len(got[0].Events) != 1 {
				t.Errorf("early=%v: incidents = %+v, want one that is %s with its event", early, got, want)
			}
		}
		settle := func() {
			for _, cmd := range store.late {
				store.apply(cmd)
				older = append(older, cmd)
			}
			store.late = nil
		}
		check(core.IncidentOpen)
		if err := m.AcknowledgeIncident("i", "ops", "default"); !core.WriteOutcomeUnknown(err) {
			t.Fatalf("error = %v, want an unknown outcome", err)
		}
		settle()
		check(core.IncidentAcked)
		if err := m.ResolveIncident("i", "ops", "default"); !core.WriteOutcomeUnknown(err) {
			t.Fatalf("error = %v, want an unknown outcome", err)
		}
		settle()
		check(core.IncidentResolved)
		// Control: an older version arriving late does not reopen it.
		if len(older) > 0 {
			store.apply(older[0])
		}
		check(core.IncidentResolved)
	}
}
