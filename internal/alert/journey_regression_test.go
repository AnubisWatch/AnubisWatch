package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRulesCoverJourneys(t *testing.T) {
	journey := &core.Soul{ID: "j", Name: "Sign in", WorkspaceID: "default", Type: core.JourneyMonitorType}
	slow := core.AlertCondition{Type: "threshold", Metric: "latency", Operator: ">", Value: float64(500)}
	streak := core.AlertCondition{Type: "consecutive_failures", Threshold: 2}
	cases := map[string]struct {
		scope      core.RuleScope
		conditions []core.AlertCondition
		statuses   []core.SoulStatus
		incidents  int
	}{
		"down twice":     {conditions: []core.AlertCondition{streak}, statuses: []core.SoulStatus{core.SoulDead, core.SoulDead}, incidents: 1},
		"down once":      {conditions: []core.AlertCondition{streak}, statuses: []core.SoulStatus{core.SoulDead}},
		"journeys only":  {scope: core.RuleScope{Type: "type", SoulTypes: []string{"journey"}}, conditions: []core.AlertCondition{streak}, statuses: []core.SoulStatus{core.SoulDead, core.SoulDead}, incidents: 1},
		"other type":     {scope: core.RuleScope{Type: "type", SoulTypes: []string{"http"}}, conditions: []core.AlertCondition{streak}, statuses: []core.SoulStatus{core.SoulDead, core.SoulDead}},
		"slow":           {conditions: []core.AlertCondition{slow}, statuses: []core.SoulStatus{core.SoulAlive}},
		"status code":    {conditions: []core.AlertCondition{{Type: "threshold", Metric: "status_code", Operator: "!=", Value: float64(200)}}, statuses: []core.SoulStatus{core.SoulAlive}},
		"slow inside or": {conditions: []core.AlertCondition{{Type: "compound", Logic: "or", SubConditions: []core.AlertCondition{slow}}}, statuses: []core.SoulStatus{core.SoulAlive}},
		"slow or down":   {conditions: []core.AlertCondition{slow, streak}, statuses: []core.SoulStatus{core.SoulDead, core.SoulDead}, incidents: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m := NewManager(nil, newTestLogger())
			rule := &core.AlertRule{ID: "r", Name: "r", Enabled: true, WorkspaceID: "default", Scope: tc.scope, Conditions: tc.conditions, Channels: []string{"c"}}
			if err := m.RegisterRule(rule); err != nil {
				t.Fatal(err)
			}
			for _, status := range tc.statuses {
				m.ProcessJudgment(journey, core.SoulAlive, &core.Judgment{Status: status, Duration: 3 * time.Second, Timestamp: time.Now()})
			}
			if len(m.incidents) != tc.incidents {
				t.Fatalf("%d incidents, want %d", len(m.incidents), tc.incidents)
			}
			for _, incident := range m.incidents {
				if incident.SoulType != core.JourneyMonitorType || incident.SoulName != "Sign in" {
					t.Errorf("incident for %q of type %q", incident.SoulName, incident.SoulType)
				}
			}
			if rule.Conditions[0].Metric == "not_measured_for_journeys" {
				t.Error("the stored rule was changed")
			}
		})
	}
}

// Journeys have no stored judgments: without the in-memory window every single
// failure was 100% of a history that held nothing else.
func TestFailureRateOfAJourneyCountsItsHealthyRuns(t *testing.T) {
	m := NewManager(&rateHistoryStorage{mockAlertStorage: &mockAlertStorage{
		channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{}, incidents: map[string]*core.Incident{},
	}}, newTestLogger())
	cond := core.AlertCondition{Type: "failure_rate", Threshold: 50, Window: core.Duration{Duration: time.Hour}}
	if err := m.RegisterRule(&core.AlertRule{ID: "r", Name: "r", Enabled: true, WorkspaceID: "default", Conditions: []core.AlertCondition{cond}, Channels: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	journey := &core.Soul{ID: "j", Name: "j", WorkspaceID: "default", Type: core.JourneyMonitorType}
	start := time.Now().Add(-10 * time.Minute)
	for i, status := range []core.SoulStatus{core.SoulAlive, core.SoulAlive, core.SoulDead} {
		m.ProcessJudgment(journey, core.SoulAlive, &core.Judgment{Status: status, Timestamp: start.Add(time.Duration(i) * time.Minute)})
	}
	if len(m.incidents) != 0 {
		t.Fatal("one failure in three alerted at 50%")
	}
	m.ProcessJudgment(journey, core.SoulDead, &core.Judgment{Status: core.SoulDead, Timestamp: start.Add(3 * time.Minute)})
	if len(m.incidents) != 1 {
		t.Fatal("two failures in four did not alert at 50%")
	}
}
