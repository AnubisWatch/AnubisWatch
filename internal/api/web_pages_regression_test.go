package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func webPageRequest(method, id string, body any) (*Context, *httptest.ResponseRecorder) {
	data, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	return &Context{
		Request:   httptest.NewRequest(method, "/", strings.NewReader(string(data))),
		Response:  rec,
		Params:    map[string]string{"id": id},
		Workspace: "default",
		User:      &User{Role: "admin", Workspace: "default"},
	}, rec
}

// A dashboard without a name is a blank card that nothing identifies.
func TestDashboardNeedsAName(t *testing.T) {
	store := newMockStorage()
	server := &RESTServer{store: store, logger: newTestLogger()}
	create := func(name string) *httptest.ResponseRecorder {
		ctx, rec := webPageRequest(http.MethodPost, "", map[string]any{"name": name})
		if err := server.handleCreateDashboard(ctx); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	for _, name := range []string{"", "  "} {
		if rec := create(name); rec.Code != http.StatusBadRequest {
			t.Errorf("create %q: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := create("Ops")
	var made core.CustomDashboard
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("control: %d %s", rec.Code, rec.Body)
	}

	update := func(id, name string) int {
		ctx, rec := webPageRequest(http.MethodPut, id, map[string]any{"name": name})
		if err := server.handleUpdateDashboard(ctx); err != nil {
			t.Fatal(err)
		}
		return rec.Code
	}
	if code := update(made.ID, " "); code != http.StatusBadRequest {
		t.Errorf("rename to a blank name: %d", code)
	}
	if code := update(made.ID, "Ops 2"); code != http.StatusOK {
		t.Errorf("rename: %d", code)
	}
	// One stored without a name before stays editable.
	_ = store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "old", WorkspaceID: "default"})
	if code := update("old", ""); code != http.StatusOK {
		t.Errorf("a stored nameless dashboard: %d", code)
	}
}

func updateChannelConfig(t *testing.T, kind core.AlertChannelType, stored, sent map[string]any) (int, string, map[string]any) {
	t.Helper()
	alert := &mockAlertManager{channels: map[string]*core.AlertChannel{
		"c": {ID: "c", Name: "Ops", Type: kind, WorkspaceID: "default", Config: stored},
	}}
	server := &RESTServer{alert: alert, store: newMockStorage(), logger: newTestLogger()}
	ctx, rec := webPageRequest(http.MethodPut, "c", core.AlertChannel{Name: "Ops", Type: kind, Enabled: true, Config: sent})
	if err := server.handleUpdateChannel(ctx); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String(), alert.channels["c"].Config
}

// An SMTP server that stopped asking for a login: the user name could not be
// removed, because an empty value meant "keep".
func TestOptionalChannelSettingCanBeCleared(t *testing.T) {
	sent := storedEmailConfig()
	sent["username"], sent["password"] = "", redactedSecretValue
	_, _, config := updateChannelConfig(t, core.ChannelEmail, storedEmailConfig(), sent)
	if _, ok := config["username"]; ok {
		t.Errorf("username was kept: %v", config)
	}
	if _, ok := config["password"]; ok {
		t.Error("the password of the removed user name was kept")
	}
	if config["smtp_host"] != "mail.example.com" {
		t.Errorf("other settings changed: %v", config)
	}

	// Controls: markers, empty secrets and missing keys keep what is stored.
	for name, change := range map[string]func(map[string]any){
		"marker":       func(c map[string]any) { c["username"], c["password"] = redactedSecretValue, redactedSecretValue },
		"empty secret": func(c map[string]any) { c["password"] = "" },
		"missing key":  func(c map[string]any) { delete(c, "username"); delete(c, "password") },
	} {
		sent := storedEmailConfig()
		change(sent)
		if _, _, config := updateChannelConfig(t, core.ChannelEmail, storedEmailConfig(), sent); !reflect.DeepEqual(config, storedEmailConfig()) {
			t.Errorf("%s: %v", name, config)
		}
	}
}

// Without a server ntfy.sh is used, so clearing it changes who gets the token.
func TestClearedNtfyServerDoesNotTakeTheTokenAlong(t *testing.T) {
	stored := func() map[string]any {
		return map[string]any{"server": "https://ntfy.example.com", "topic": "ops", "token": "tk"}
	}
	code, body, config := updateChannelConfig(t, core.ChannelNtfy, stored(), map[string]any{"server": "", "topic": "ops", "token": redactedSecretValue})
	if code != http.StatusBadRequest || !strings.Contains(body, "re-entered") || !reflect.DeepEqual(config, stored()) {
		t.Errorf("stored token: %d %s %v", code, body, config)
	}
	code, body, config = updateChannelConfig(t, core.ChannelNtfy, stored(), map[string]any{"server": "", "topic": "ops", "token": "new"})
	if want := map[string]any{"topic": "ops", "token": "new"}; code != http.StatusOK || !reflect.DeepEqual(config, want) {
		t.Errorf("new token: %d %s %v", code, body, config)
	}
}

func updateSoulHTTP(t *testing.T, stored core.Soul, change func(soul map[string]any)) (int, string, *core.Soul) {
	t.Helper()
	store := newMockStorage()
	stored.ID, stored.WorkspaceID, stored.Name, stored.Type = "s", "default", "API", core.CheckHTTP
	stored.ApplyDefaults()
	store.souls["s"] = &stored
	server := &RESTServer{store: store, logger: newTestLogger()}

	// What the dashboard does: send back what it was given, with a change.
	view, _ := json.Marshal(redactedSoulDTOFromCore(&stored))
	var sent map[string]any
	if err := json.Unmarshal(view, &sent); err != nil {
		t.Fatal(err)
	}
	change(sent)
	ctx, rec := webPageRequest(http.MethodPut, "s", sent)
	if err := server.handleUpdateSoul(ctx); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String(), store.souls["s"]
}

func soulWithHeaders() core.Soul {
	return core.Soul{Target: "https://api.example.com/", HTTP: &core.HTTPConfig{
		Method: "GET", ValidStatus: []int{200}, Headers: map[string]string{"X-Key": "k", "X-Old": "o"},
	}}
}

func TestMonitorHeaderCanBeRemoved(t *testing.T) {
	headers := func(sent map[string]any, h map[string]any) { sent["http"].(map[string]any)["headers"] = h }
	for name, tc := range map[string]struct{ sent, want map[string]any }{
		"control: all kept": {map[string]any{"X-Key": redactedSecretValue, "X-Old": redactedSecretValue}, map[string]any{"X-Key": "k", "X-Old": "o"}},
		"one removed":       {map[string]any{"X-Key": redactedSecretValue}, map[string]any{"X-Key": "k"}},
		"all removed":       {map[string]any{}, map[string]any{}},
	} {
		_, _, soul := updateSoulHTTP(t, soulWithHeaders(), func(s map[string]any) { headers(s, tc.sent) })
		got := map[string]any{}
		for k, v := range soul.HTTP.Headers {
			got[k] = v
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// A body without the headers says nothing about them.
	_, _, soul := updateSoulHTTP(t, soulWithHeaders(), func(s map[string]any) { delete(s["http"].(map[string]any), "headers") })
	if len(soul.HTTP.Headers) != 2 {
		t.Errorf("headers left out: %v", soul.HTTP.Headers)
	}
}

// Another address does not get the stored header. The marker was stored
// instead, and sent to the monitored server as the header's value.
func TestMonitorNeverStoresTheRedactionMarker(t *testing.T) {
	move := func(s map[string]any) { s["target"] = "https://other.example.com/" }
	code, body, soul := updateSoulHTTP(t, soulWithHeaders(), move)
	if code != http.StatusBadRequest || !strings.Contains(body, "X-Key") {
		t.Errorf("got %d %s", code, body)
	}
	if soul.HTTP.Headers["X-Key"] != "k" {
		t.Errorf("stored %v", soul.HTTP.Headers)
	}
	code, body, soul = updateSoulHTTP(t, soulWithHeaders(), func(s map[string]any) {
		move(s)
		s["http"].(map[string]any)["headers"] = map[string]any{"X-Key": "typed again"}
	})
	if code != http.StatusOK || soul.HTTP.Headers["X-Key"] != "typed again" {
		t.Errorf("control: %d %s %v", code, body, soul.HTTP.Headers)
	}
}

// Pausing a monitor in the dashboard sends it back as it was shown.
func TestMonitorSentBackAsShownIsUnchanged(t *testing.T) {
	pause := func(s map[string]any) { s["enabled"] = false }
	stored := soulWithHeaders()
	stored.HTTP.ResponseHeaders = map[string]string{"X-Env": "prod"}
	_, _, soul := updateSoulHTTP(t, stored, pause)
	if soul.HTTP.ResponseHeaders["X-Env"] != "prod" {
		t.Errorf("response header check became %v", soul.HTTP.ResponseHeaders)
	}
	stored = soulWithHeaders()
	stored.Target = "https://user:pw@api.example.com/"
	_, _, soul = updateSoulHTTP(t, stored, pause)
	if soul.Target != "https://user:pw@api.example.com/" || soul.HTTP.Headers["X-Key"] != "k" {
		t.Errorf("lost the login: %s %v", soul.Target, soul.HTTP.Headers)
	}
}

func TestJourneyHeaderAndVariableCanBeRemoved(t *testing.T) {
	journey := func(values map[string]string) *core.JourneyConfig {
		return &core.JourneyConfig{Variables: values, Steps: []core.JourneyStep{{
			Name: "a", Type: core.CheckHTTP, Target: "https://api.example.com", HTTP: &core.HTTPConfig{Method: "GET", Headers: values},
		}}}
	}
	sent := journey(map[string]string{"X-Key": redactedSecretValue})
	if err := MergeJourneySecrets(journey(map[string]string{"X-Key": "k", "X-Old": "o"}), sent); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"X-Key": "k"}
	if !reflect.DeepEqual(sent.Variables, want) || !reflect.DeepEqual(sent.Steps[0].HTTP.Headers, want) {
		t.Errorf("variables %v, headers %v, want %v", sent.Variables, sent.Steps[0].HTTP.Headers, want)
	}
}
