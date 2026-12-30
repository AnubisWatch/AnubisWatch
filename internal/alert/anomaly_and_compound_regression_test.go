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
