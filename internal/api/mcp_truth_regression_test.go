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

// An assistant repeats what these answers say, so they must match the
// dashboard: an outage must never read as "no incidents" or "operational".

func outageMCP(t *testing.T) *MCPServer {
	t.Helper()
	store := newMockStorage()
	now := time.Now()
	for id, status := range map[string]core.SoulStatus{"up": core.SoulAlive, "down": core.SoulDead} {
		store.souls[id] = &core.Soul{ID: id, Name: id, Type: core.CheckHTTP, Enabled: true, WorkspaceID: "default"}
		store.judgments[id] = &core.Judgment{ID: "j-" + id, SoulID: id, Status: status, Message: "HTTP 500", Timestamp: now.Add(-time.Minute)}
	}
	alerts := &mockAlertManager{incidents: []*core.Incident{
		{ID: "inc-1", SoulID: "down", WorkspaceID: "default", Status: core.IncidentOpen, StartedAt: now},
		{ID: "inc-2", SoulID: "down", WorkspaceID: "default", Status: core.IncidentResolved, StartedAt: now.Add(-time.Hour)},
		{ID: "inc-other", SoulID: "x", WorkspaceID: "other", Status: core.IncidentOpen, StartedAt: now},
	}}
	return NewMCPServer(store, &mockProbeEngine{}, alerts, newTestLogger())
}

func mcpPost(t *testing.T, s *MCPServer, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(body))
	req = req.WithContext(core.ContextWithWorkspaceID(req.Context(), "default"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", w.Body.String(), err)
		}
	}
	return w, out
}

// mcpToolText returns the first text block of a successful tool call.
func mcpToolText(t *testing.T, s *MCPServer, name, args string) string {
	t.Helper()
	_, out := mcpPost(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
	result, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("%s failed: %v", name, out)
	}
	return result["content"].([]any)[0].(map[string]any)["text"].(string)
}

func TestMCPListIncidentsShowsTheOutage(t *testing.T) {
	s := outageMCP(t)
	for _, tt := range []struct{ args, want, not string }{
		{`{}`, "inc-1", "inc-2"},
		{`{"status":"firing"}`, "inc-1", "inc-2"},
		{`{"status":"resolved"}`, "inc-2", "inc-1"},
	} {
		got := mcpToolText(t, s, "list_incidents", tt.args)
		if !strings.Contains(got, tt.want) || strings.Contains(got, tt.not) || strings.Contains(got, "inc-other") {
			t.Errorf("list_incidents %s = %s", tt.args, got)
		}
	}
	if _, out := mcpPost(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_incidents","arguments":{"status":"nonsense"}}}`); out["error"] == nil {
		t.Errorf("an unknown status must be refused, not answered with an empty list: %v", out)
	}
}

func TestMCPListSoulsReportsAndFiltersStatus(t *testing.T) {
	s := outageMCP(t)
	var souls []map[string]any
	if err := json.Unmarshal([]byte(mcpToolText(t, s, "list_souls", `{"status":"dead"}`)), &souls); err != nil {
		t.Fatal(err)
	}
	if len(souls) != 1 || souls[0]["id"] != "down" || souls[0]["status"] != "dead" {
		t.Errorf("dead souls = %v", souls)
	}
	if got := mcpToolText(t, s, "get_soul", `{"soul_id":"up"}`); !strings.Contains(got, `"status":"alive"`) {
		t.Errorf("get_soul does not say the status: %s", got)
	}
}

func TestMCPCurrentStatusIsRealAndText(t *testing.T) {
	_, out := mcpPost(t, outageMCP(t), `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"anubis://status/current"}}`)
	text, ok := out["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !ok {
		t.Fatalf("resource text must be a string: %v", out)
	}
	if strings.Contains(text, "operational") || !strings.Contains(text, `"dead":1`) || !strings.Contains(text, `"open_incidents":1`) {
		t.Errorf("status during an outage = %s", text)
	}
}

// Clients send notifications/initialized after initialize and expect 202
// without a body; ping keeps a session alive.
func TestMCPHandshake(t *testing.T) {
	s := outageMCP(t)
	if w, _ := mcpPost(t, s, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != http.StatusAccepted || w.Body.Len() != 0 {
		t.Errorf("notification answered %d %s", w.Code, w.Body.String())
	}
	if _, out := mcpPost(t, s, `{"jsonrpc":"2.0","id":2,"method":"ping"}`); out["error"] != nil || out["result"] == nil {
		t.Errorf("ping = %v", out)
	}
	if _, out := mcpPost(t, s, `{"jsonrpc":"2.0","id":3,"method":"nope"}`); out["error"] == nil {
		t.Errorf("unknown method accepted: %v", out)
	}
}

func TestMCPToolListingMatchesTheCallableTools(t *testing.T) {
	s := outageMCP(t)
	rest := &RESTServer{mcp: s, logger: newTestLogger()}
	w := httptest.NewRecorder()
	if err := rest.handleMCPTools(&Context{Request: httptest.NewRequest("GET", "/api/v1/mcp/tools", nil), Response: w}); err != nil {
		t.Fatal(err)
	}
	var listed []struct{ Name string }
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != len(s.tools) {
		t.Errorf("listed %d tools, callable %d", len(listed), len(s.tools))
	}
	for _, tool := range listed {
		if _, ok := s.tools[tool.Name]; !ok {
			t.Errorf("%s is listed but cannot be called", tool.Name)
		}
	}
}
