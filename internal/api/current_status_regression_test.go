package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// statusSurfaces reads the current state of one monitor from every endpoint
// that sums up the workspace.
func statusSurfaces(t *testing.T, enabled bool, status core.SoulStatus, age time.Duration) (public, page, pageHTML string, overview map[string]int, widget map[string]int) {
	t.Helper()
	store := newMockStorage()
	soul := &core.Soul{ID: "s1", Name: "Nightly", Type: core.CheckHTTP, WorkspaceID: "default", Enabled: enabled}
	store.souls["s1"] = soul
	store.judgments["j1"] = &core.Judgment{ID: "j1", SoulID: "s1", Status: status, Timestamp: time.Now().Add(-age)}
	s := &RESTServer{store: store, alert: &mockAlertManager{}, router: &Router{routes: map[string]map[string]Handler{}}, logger: newTestLogger()}

	get := func(h Handler) []byte {
		rec := httptest.NewRecorder()
		if err := h(&Context{Request: httptest.NewRequest("GET", "/x", nil), Response: rec}); err != nil {
			t.Fatal(err)
		}
		return rec.Body.Bytes()
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(get(s.handlePublicStatus), &body); err != nil {
		t.Fatal(err)
	}
	public = body.Status
	if err := json.Unmarshal(get(s.handleStatusPage), &body); err != nil {
		t.Fatal(err)
	}
	page = body.Status
	_, pageHTML, _ = strings.Cut(string(get(s.handleStatusPageHTML)), `<div class="status-badge `)
	stats, err := s.statsOverview("default")
	if err != nil {
		t.Fatal(err)
	}
	return public, page, pageHTML, stats["souls"].(map[string]int), s.monitorsByStatus([]*core.Soul{soul})
}

// A monitor checked less often than once an hour (or a day) still has a
// current state between two checks: the last one.
func TestStatusOfRarelyCheckedMonitor(t *testing.T) {
	for _, age := range []time.Duration{10 * time.Minute /* control */, 2 * time.Hour, 30 * time.Hour} {
		public, page, html, overview, _ := statusSurfaces(t, true, core.SoulDead, age)
		if public != "major_outage" || page != "major_outage" || !strings.Contains(html, "Major System Outage") || overview["dead"] != 1 {
			t.Errorf("down, last checked %v ago: public %q, page %q, overview %v", age, public, page, overview)
		}
	}
}

// A paused monitor is not being checked, so its last result says nothing
// about now.
func TestStatusOfPausedMonitor(t *testing.T) {
	public, page, html, overview, widget := statusSurfaces(t, false, core.SoulDead, 10*time.Minute)
	if public != "operational" || page != "operational" || strings.Contains(html, "Outage") || overview["dead"] != 0 || overview["unknown"] != 1 || widget["unhealthy"] != 0 {
		t.Errorf("paused while down: public %q, page %q, overview %v, widget %v", public, page, overview, widget)
	}
	_, _, _, overview, widget = statusSurfaces(t, false, core.SoulAlive, 10*time.Minute)
	if overview["healthy"] != 0 || widget["healthy"] != 0 {
		t.Errorf("paused while up: overview %v, widget %v", overview, widget)
	}
}
