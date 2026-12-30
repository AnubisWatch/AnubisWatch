package alert

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestCheckAnomalyWithNilStorageDoesNotPanic(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewManager(nil, logger)
	if err := m.RegisterRule(&core.AlertRule{
		ID: "r-anom", Name: "Latency anomaly", Enabled: true, WorkspaceID: "default",
		Conditions: []core.AlertCondition{{Type: "anomaly", Metric: "latency", Operator: ">", Value: float64(100)}},
	}); err != nil {
		t.Fatalf("RegisterRule: %v", err)
	}

	soul := &core.Soul{ID: "soul-1", Name: "API", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{
		ID: "j1", SoulID: "soul-1", Status: core.SoulAlive, Duration: 250 * time.Millisecond, Timestamp: time.Now().UTC(),
	})

	if got := len(m.ListActiveIncidents()); got != 1 {
		t.Fatalf("active incidents = %d, want 1", got)
	}
}

func TestCompoundConditionEvaluatesConsecutiveFailures(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewManager(nil, logger)
	if err := m.RegisterRule(&core.AlertRule{
		ID: "r-compound", Name: "Compound consecutive", Enabled: true, WorkspaceID: "default",
		Conditions: []core.AlertCondition{{
			Type:  "compound",
			Logic: "and",
			SubConditions: []core.AlertCondition{
				{Type: "consecutive_failures", Threshold: 2},
				{Type: "threshold", Metric: "latency", Operator: ">", Value: float64(100)},
			},
		}},
	}); err != nil {
		t.Fatalf("RegisterRule: %v", err)
	}

	soul := &core.Soul{ID: "soul-1", Name: "API", WorkspaceID: "default"}
	dead := func(id string) *core.Judgment {
		return &core.Judgment{ID: id, SoulID: "soul-1", Status: core.SoulDead, Duration: 500 * time.Millisecond, Timestamp: time.Now().UTC()}
	}

	m.ProcessJudgment(soul, core.SoulAlive, dead("j1"))
	if got := len(m.ListActiveIncidents()); got != 0 {
		t.Fatalf("incidents after 1 failure = %d, want 0", got)
	}
	m.ProcessJudgment(soul, core.SoulDead, dead("j2"))
	if got := len(m.ListActiveIncidents()); got != 1 {
		t.Fatalf("incidents after 2 failures = %d, want 1", got)
	}
}
