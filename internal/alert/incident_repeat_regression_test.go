package alert

import (
	"errors"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type countingIncidentStore struct {
	*mockAlertStorage
	saves int
	err   error
}

func (s *countingIncidentStore) SaveIncident(incident *core.Incident) error {
	s.saves++
	if s.err != nil {
		return s.err
	}
	return s.mockAlertStorage.SaveIncident(incident)
}

// A monitor that stayed down saved its whole incident on every check. In a
// cluster each save is a Raft entry of up to 60 kB.
func TestIncidentIsSavedOnlyWhenSomethingChanges(t *testing.T) {
	store := &countingIncidentStore{mockAlertStorage: &mockAlertStorage{}}
	m := NewManager(store, newTestLogger())
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	soul := &core.Soul{ID: "s", WorkspaceID: "default", Name: "API"}
	fail := func(times int, message string) {
		for range times {
			m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{SoulID: "s", Status: core.SoulDead, Message: message})
		}
	}

	// The first save fails, as without a cluster leader: checks retry it.
	store.err = errors.New("no leader")
	fail(3, "HTTP 503")
	if store.saves != 3 {
		t.Fatalf("%d attempts while saving fails, want 3", store.saves)
	}
	store.err, store.saves = nil, 0
	fail(100, "HTTP 503")
	if store.saves != 1 {
		t.Fatalf("%d saves for 100 equal checks, want 1", store.saves)
	}
	fail(100, "connection refused")
	if store.saves != 2 {
		t.Fatalf("%d saves after the message changed once, want 2", store.saves)
	}
	if events := m.ListIncidents()[0].Events; len(events) != 2 || events[0].Message != "HTTP 503" || events[1].Message != "connection refused" {
		t.Fatalf("events = %+v, want each message once", events)
	}
}
