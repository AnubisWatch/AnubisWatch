package alert

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Acknowledging a resolved incident opened it again, and the next successful
// check announced a second recovery. Resolving it again changed who resolved it.
func TestResolvedIncidentStaysResolved(t *testing.T) {
	m := NewManager(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.LoadIncident(&core.Incident{ID: "i", WorkspaceID: "default", Status: core.IncidentOpen})
	get := func() *core.Incident { return m.ListIncidents()[0] }

	// Control: an open one is acknowledged, then resolved.
	if err := m.AcknowledgeIncident("i", "first", "default"); err != nil || get().Status != core.IncidentAcked {
		t.Fatalf("acknowledge: %v, status %s", err, get().Status)
	}
	if err := m.ResolveIncident("i", "first", "default"); err != nil || get().Status != core.IncidentResolved {
		t.Fatalf("resolve: %v, status %s", err, get().Status)
	}
	at := *get().ResolvedAt

	var conflict *core.ConflictError
	if err := m.AcknowledgeIncident("i", "second", "default"); !errors.As(err, &conflict) {
		t.Errorf("acknowledging a resolved incident: error = %v, want a conflict", err)
	}
	if err := m.ResolveIncident("i", "second", "default"); err != nil {
		t.Errorf("resolving it again: %v", err)
	}
	if got := get(); got.Status != core.IncidentResolved || got.ResolvedBy != "first" || got.AckedBy != "first" || !got.ResolvedAt.Equal(at) {
		t.Errorf("incident changed: %+v", got)
	}
}
