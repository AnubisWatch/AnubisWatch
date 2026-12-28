package alert

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The incident list handed out the incidents the manager goes on changing. A
// page that loaded while a monitor recovered encoded an incident another
// goroutine was writing.
func TestIncidentListIsNotChangedAfterwards(t *testing.T) {
	m := NewManager(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rule := &core.AlertRule{ID: "r"}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	event := func(msg string) *core.AlertEvent {
		return &core.AlertEvent{SoulID: "s", Status: core.SoulDead, Message: msg, Timestamp: time.Now()}
	}
	m.recordIncident(rule, soul, event("first"))

	for name, list := range map[string]func() []*core.Incident{"all": m.ListIncidents, "active": m.ListActiveIncidents} {
		t.Run(name, func(t *testing.T) {
			got := list()
			if len(got) != 1 || got[0].Status != core.IncidentOpen {
				t.Fatalf("control: %v", got)
			}
			before, err := json.Marshal(got[0])
			if err != nil {
				t.Fatal(err)
			}
			m.recordIncident(rule, soul, event("later, for "+name))
			after, err := json.Marshal(got[0])
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Errorf("a listed incident changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// Retention deletes old incidents from storage; a server that keeps running
// has to forget them too.
func TestExpiredIncidentsAreForgotten(t *testing.T) {
	m := NewManager(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	now := time.Now()
	old, recent := now.Add(-367*24*time.Hour), now.Add(-365*24*time.Hour)
	for _, inc := range []*core.Incident{
		{ID: "expired", Status: core.IncidentResolved, StartedAt: old, ResolvedAt: &old},
		{ID: "recent", Status: core.IncidentResolved, StartedAt: old, ResolvedAt: &recent},
		{ID: "open", Status: core.IncidentOpen, StartedAt: old},
	} {
		m.LoadIncident(inc)
	}
	m.forgetExpiredIncidents(now)
	got := map[string]bool{}
	for _, inc := range m.ListIncidents() {
		got[inc.ID] = true
	}
	if len(got) != 2 || got["expired"] {
		t.Errorf("kept %v, want recent and open", got)
	}
}
