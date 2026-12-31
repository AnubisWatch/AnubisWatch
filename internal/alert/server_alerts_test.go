package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestServerAlertsTellEachChannelOnce(t *testing.T) {
	publishSSRFPolicy(t, true)
	var got []string
	status := http.StatusOK
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if status == http.StatusOK {
			got = append(got, r.URL.Path+" "+body["status"].(string)+" "+body["soul_id"].(string)+" "+body["message"].(string))
		}
		w.WriteHeader(status)
	}))
	defer hook.Close()

	m := NewManager(nil, newTestLogger())
	add := func(id string, enabled, serverAlerts bool) {
		t.Helper()
		if err := m.RegisterChannel(&core.AlertChannel{ID: id, Name: id, Type: core.ChannelWebHook, Enabled: enabled,
			ServerAlerts: serverAlerts, WorkspaceID: "default", Config: map[string]any{"url": hook.URL + "/" + id}}); err != nil {
			t.Fatal(err)
		}
	}
	add("ops", true, true)
	add("customers", true, false)
	add("off", false, true)
	dir := t.TempDir()
	a := m.NewServerAlerts("one", dir, "")
	expect := func(step string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: sent %q, want %q", step, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: sent %q, want %q", step, got, want)
			}
		}
		got = nil
	}

	a.Update(context.Background(), false, "fine")
	expect("no problem")
	status = http.StatusServiceUnavailable
	a.Update(context.Background(), true, "low")
	if a.Active() {
		t.Fatal("a channel that refused the message counts as told")
	}
	status = http.StatusOK
	a.Update(context.Background(), true, "low")
	expect("retry", "/ops degraded server-one low")
	a.Update(context.Background(), true, "low")
	expect("unchanged")
	add("late", true, true)
	a.Update(context.Background(), true, "low")
	expect("channel added meanwhile", "/late degraded server-one low")

	// The usual cure is a restart with more memory: the all-clear still comes.
	a = m.NewServerAlerts("one", dir, "")
	if !a.Active() {
		t.Fatal("forgotten over a restart")
	}
	if err := m.DeleteChannel("late"); err != nil {
		t.Fatal(err)
	}
	a.Update(context.Background(), false, "fine")
	expect("over", "/ops alive server-one fine")
	a.Update(context.Background(), false, "fine")
	expect("still over")
	if a.Active() || m.NewServerAlerts("one", dir, "").Active() {
		t.Fatal("still active after the all-clear")
	}

	if err := os.WriteFile(filepath.Join(dir, "server-alerts.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if m.NewServerAlerts("one", dir, "").Active() {
		t.Fatal("a damaged file counts as a problem")
	}
}

func TestServerAlertsOnlyInDefaultWorkspace(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	channel := &core.AlertChannel{ID: "c", Name: "c", Type: core.ChannelSlack, ServerAlerts: true, WorkspaceID: "customer",
		Config: map[string]any{"webhook_url": "https://hooks.slack.com/services/x"}}
	if err := m.RegisterChannel(channel); err == nil {
		t.Fatal("a customer's channel may listen to the operator's servers")
	}
}

func TestSubjectLabel(t *testing.T) {
	if got := subjectLabel(&core.AlertEvent{Kind: core.AlertKindServer}); got != "Server" {
		t.Fatal(got)
	}
	if got := subjectLabel(&core.AlertEvent{}); got != "Monitor" {
		t.Fatal(got)
	}
}
