package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A rule naming a channel that does not exist was stored: it opened incidents
// and notified nobody.
func TestRuleRefusesUnknownChannel(t *testing.T) {
	server, alert := ruleMetricServer()
	alert.channels["foreign"] = &core.AlertChannel{ID: "foreign", WorkspaceID: "elsewhere"}
	escalated := metricRule("latency")
	escalated.Escalation = &core.EscalationPolicy{Stages: []core.EscalationStage{{Channels: []string{"gone"}}}}
	rules := map[string]core.AlertRule{"gone": escalated}
	for _, id := range []string{"null", "foreign"} {
		rule := metricRule("latency")
		rule.Channels = []string{"channel-1", id}
		rules[id] = rule
	}
	for id, rule := range rules {
		w := sendRule(t, server, "POST", "/api/v1/rules", rule)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unknown channel") || !strings.Contains(w.Body.String(), id) {
			t.Errorf("create with channel %q = %d %s, want 400 naming it", id, w.Code, w.Body)
		}
	}
}

// A rule whose channel was deleted can still be switched off, but cannot be
// given another channel that does not exist.
func TestRuleWithDeletedChannelStaysEditable(t *testing.T) {
	server, alert := ruleMetricServer()
	stored := metricRule("latency")
	stored.ID, stored.WorkspaceID, stored.Channels = "rule-1", "default", []string{"deleted"}
	alert.rules = map[string]*core.AlertRule{"rule-1": &stored}

	off := stored
	off.Enabled = false
	if w := sendRule(t, server, "PUT", "/api/v1/rules/rule-1", off); w.Code != http.StatusOK {
		t.Fatalf("switching off = %d %s, want 200", w.Code, w.Body)
	}
	off.Channels = []string{"other"}
	if w := sendRule(t, server, "PUT", "/api/v1/rules/rule-1", off); w.Code != http.StatusBadRequest {
		t.Fatalf("new unknown channel = %d %s, want 400", w.Code, w.Body)
	}
}

type laggingCluster struct {
	mockClusterManager
	barrier func() error
}

func (c *laggingCluster) ReadBarrier() error { return c.barrier() }

// A rule created right after its channel, through another node, was refused
// until the channel had replicated.
func TestRuleWaitsForChannelFromAnotherNode(t *testing.T) {
	server, alert := ruleMetricServer()
	rule := metricRule("latency")
	rule.Channels = []string{"late"}
	server.cluster = &laggingCluster{barrier: func() error {
		alert.channels["late"] = &core.AlertChannel{ID: "late", WorkspaceID: "default"}
		return nil
	}}
	if w := sendRule(t, server, "POST", "/api/v1/rules", rule); w.Code != http.StatusCreated {
		t.Fatalf("channel that arrives = %d %s, want 201", w.Code, w.Body)
	}
	server.cluster = &laggingCluster{barrier: func() error { return nil }}
	rule.Channels = []string{"never"}
	if w := sendRule(t, server, "POST", "/api/v1/rules", rule); w.Code != http.StatusBadRequest {
		t.Fatalf("channel that never arrives = %d, want 400", w.Code)
	}
	// Without a leader nothing is known; saving the rule reports that.
	server.cluster = &laggingCluster{barrier: func() error { return errors.New("no leader") }}
	if w := sendRule(t, server, "POST", "/api/v1/rules", rule); w.Code == http.StatusBadRequest {
		t.Fatalf("no leader = %d, must not blame the channel", w.Code)
	}
}
