package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The list came in the random order of a map, so the page shuffled with every
// refresh, and it always carried every resolved incident.
func TestIncidentListOrderAndLimit(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 5, 1, 0, minute, 0, 0, time.UTC) }
	s := &RESTServer{alert: &mockAlertManager{incidents: []*core.Incident{
		{ID: "r2", Status: core.IncidentResolved, StartedAt: at(2)},
		{ID: "o1", Status: core.IncidentOpen, StartedAt: at(1)},
		{ID: "r4", Status: core.IncidentResolved, StartedAt: at(4)},
		{ID: "a0", Status: core.IncidentAcked, StartedAt: at(0)},
		{ID: "r3", Status: core.IncidentResolved, StartedAt: at(3)},
	}}}
	for query, want := range map[string]string{
		"":                                  "r4 r3 r2 o1 a0",
		"?resolved_limit=2":                 "r4 r3 o1 a0",
		"?resolved_limit=0":                 "o1 a0",
		"?resolved_limit=9":                 "r4 r3 r2 o1 a0",
		"?status=resolved&resolved_limit=1": "r4",
		"?resolved_limit=-1":                "400",
		"?resolved_limit=x":                 "400",
	} {
		rec := httptest.NewRecorder()
		ctx := &Context{Request: httptest.NewRequest(http.MethodGet, "/api/v1/incidents"+query, nil), Response: rec, Workspace: "default"}
		if err := s.handleListIncidents(ctx); err != nil {
			t.Fatal(err)
		}
		got := "400"
		if rec.Code != http.StatusBadRequest {
			var list []core.Incident
			if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
				t.Fatalf("%q: %v", query, err)
			}
			ids := make([]string, len(list))
			for i, inc := range list {
				ids[i] = inc.ID
			}
			got = strings.Join(ids, " ")
		}
		if got != want {
			t.Errorf("%q: %s, want %s", query, got, want)
		}
	}
}
