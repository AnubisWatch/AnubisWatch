package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// An update without "enabled" switched channels, rules and journeys off, so
// alerts stopped without a word. Monitors and status pages keep the value.
func TestUpdateWithoutEnabledKeepsIt(t *testing.T) {
	const channel = `"name":"c","type":"webhook","config":{"url":"https://hooks.example/x"}`
	const rule = `"name":"r","conditions":[{"type":"status_change","from":"alive","to":"dead"}],"channels":["c1"]`
	const journey = `"name":"j","steps":[{"name":"s","type":"http","target":"https://example.com"}]`
	for _, tt := range []struct {
		name, path, body string
		stored, want     bool
	}{
		{"channel", "channels/c1", channel, true, true},
		{"rule", "rules/r1", rule, true, true},
		{"journey", "journeys/j1", journey, true, true},
		{"channel stays off", "channels/c1", channel, false, false},
		{"rule stays off", "rules/r1", rule, false, false},
		{"journey stays off", "journeys/j1", journey, false, false},
		{"channel switched off", "channels/c1", channel + `,"enabled":false`, true, false},
		{"rule switched off", "rules/r1", rule + `,"enabled":false`, true, false},
		{"journey switched on", "journeys/j1", journey + `,"enabled":true`, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server, storage, _, router := newSoulCreateServer()
			alerts := &mockAlertManager{
				channels: map[string]*core.AlertChannel{"c1": {ID: "c1", WorkspaceID: "default", Name: "c", Type: core.ChannelWebHook, Enabled: tt.stored, Config: map[string]any{"url": "https://hooks.example/x"}}},
				rules:    map[string]*core.AlertRule{"r1": {ID: "r1", WorkspaceID: "default", Name: "r", Enabled: tt.stored, Channels: []string{"c1"}}},
			}
			server.alert = alerts
			storage.journeys = map[string]*core.JourneyConfig{"j1": {ID: "j1", WorkspaceID: "default", Name: "j", Enabled: tt.stored}}
			router.Handle("PUT", "/api/v1/channels/:id", server.requireAuth(server.handleUpdateChannel))
			router.Handle("PUT", "/api/v1/rules/:id", server.requireAuth(server.handleUpdateRule))
			router.Handle("PUT", "/api/v1/journeys/:id", server.requireAuth(server.handleUpdateJourney))

			req := httptest.NewRequest("PUT", "/api/v1/"+tt.path, strings.NewReader("{"+tt.body+"}"))
			req.Header.Set("Authorization", "Bearer valid-token")
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 200 {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			got := map[string]bool{"channels/c1": alerts.channels["c1"].Enabled, "rules/r1": alerts.rules["r1"].Enabled, "journeys/j1": storage.journeys["j1"].Enabled}[tt.path]
			if got != tt.want {
				t.Errorf("EXPECTED enabled %v ACTUAL %v", tt.want, got)
			}
		})
	}
}
