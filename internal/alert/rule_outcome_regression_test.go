package alert

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// inspector is a channel that accepts everything.
type inspector struct {
	mu  sync.Mutex // several channels are served at once
	got []string
}

func (i *inspector) Validate(map[string]any) error { return nil }
func (i *inspector) Send(_ context.Context, e *core.AlertEvent, ch *core.AlertChannel) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.got = append(i.got, ch.ID+" "+string(e.Status))
	return nil
}

// ruleManager runs one rule on a node without workers. Alerts stay in the queue.
func ruleManager(t *testing.T, rule core.AlertRule) (*Manager, *mockAlertStorage) {
	t.Helper()
	st := &mockAlertStorage{channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{}, incidents: map[string]*core.Incident{}}
	m := NewManager(st, newTestLogger())
	rule.ID, rule.Name, rule.Enabled = "r", "Rule", true
	rule.Channels = []string{"c"}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := m.RegisterRule(&rule); err != nil {
		t.Fatal(err)
	}
	return m, st
}

var shop = &core.Soul{ID: "s", Name: "shop", WorkspaceID: "default", Type: core.CheckHTTP}

func slowCheck(d time.Duration) *core.Judgment {
	return &core.Judgment{Status: core.SoulAlive, Duration: d, StatusCode: 200, Message: "HTTP 200",
		TLSInfo: &core.TLSInfo{Protocol: "TLS1.3", CipherSuite: "x", DaysUntilExpiry: 5}}
}

func conditions(c ...core.AlertCondition) core.AlertRule { return core.AlertRule{Conditions: c} }

// A slow response or an expiring certificate is found on a monitor that is up.
// PagerDuty and Opsgenie took that alert for a recovery and closed instead of
// opening, and the chat channels said "Up".
func TestAlertOnAMonitorThatIsUpIsNotARecovery(t *testing.T) {
	rule := conditions(core.AlertCondition{Type: "threshold", Metric: "tls_expiry_days", Operator: "<", Value: 14.0})
	rule.AutoResolve, rule.Severity = true, core.SeverityWarning
	m, _ := ruleManager(t, rule)
	m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Second))
	events := drainQueue(m)
	if len(events) != 1 {
		t.Fatalf("alerts = %d, want 1", len(events))
	}
	renewed := slowCheck(time.Second)
	renewed.TLSInfo.DaysUntilExpiry = 90
	m.ProcessJudgment(shop, core.SoulAlive, renewed)
	recovery := drainQueue(m)
	if len(recovery) != 1 {
		t.Fatalf("recoveries = %d, want 1", len(recovery))
	}

	p := answerWith(t, always(202, "{}"))
	pager := map[string]any{"integration_key": "k"}
	_ = sendVia(t, core.ChannelPagerDuty, pager, *events[0])
	_ = sendVia(t, core.ChannelPagerDuty, pager, *recovery[0])
	if got := jsonBody(t, p.sent[0])["event_action"]; got != "trigger" {
		t.Errorf("PagerDuty: expiring certificate sent as %v, want trigger", got)
	}
	if got := jsonBody(t, p.sent[1])["event_action"]; got != "resolve" {
		t.Errorf("control: recovery sent as %v, want resolve", got)
	}
	genie := map[string]any{"api_key": "k"}
	_ = sendVia(t, core.ChannelOpsGenie, genie, *events[0])
	_ = sendVia(t, core.ChannelOpsGenie, genie, *recovery[0])
	if strings.HasSuffix(p.sent[2].url.Path, "/close") {
		t.Error("Opsgenie: expiring certificate closes an alert instead of creating one")
	}
	if !strings.HasSuffix(p.sent[3].url.Path, "/close") {
		t.Error("control: recovery does not close the Opsgenie alert")
	}
	_ = sendVia(t, core.ChannelDiscord, map[string]any{"webhook_url": "https://1.1.1.1/x"}, *events[0])
	if content, _ := jsonBody(t, p.sent[4])["content"].(string); strings.Contains(content, "Up") {
		t.Errorf("the alert reads like a recovery: %q", content)
	}
}

// After a recovery notice a new breach alerts at once, whatever the cooldown.
func TestBreachAfterRecoveryAlertsInsideTheCooldown(t *testing.T) {
	rule := conditions(core.AlertCondition{Type: "threshold", Metric: "latency", Operator: ">", Value: 500.0})
	rule.AutoResolve, rule.Cooldown = true, core.Duration{Duration: time.Hour}
	m, _ := ruleManager(t, rule)
	for cycle := 1; cycle <= 2; cycle++ {
		m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Second))
		m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Second)) // same breach: silent
		if n := len(drainQueue(m)); n != 1 {
			t.Fatalf("breach %d: alerts = %d, want 1", cycle, n)
		}
		m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Millisecond))
		if n := len(drainQueue(m)); n != 1 {
			t.Fatalf("recovery %d: notices = %d, want 1", cycle, n)
		}
	}
}

// YAML numbers are ints and the documentation writes durations as strings.
// Both were read as 0: "fewer than 14 days" never fired, "slower than 2000 ms"
// always did.
func TestThresholdValuesFromTheConfigFile(t *testing.T) {
	for _, tc := range []struct {
		name, condition string
		duration        time.Duration
		want            int
	}{
		{"int, breached", `{type: threshold, metric: tls_expiry_days, operator: "<", value: 14}`, time.Second, 1},
		{"int, not breached", `{type: threshold, metric: latency, operator: ">", value: 2000}`, time.Second, 0},
		{"duration, breached", `{type: threshold, metric: latency, operator: ">", value: "500ms"}`, time.Second, 1},
		{"duration, not breached", `{type: threshold, metric: latency, operator: ">", value: "1.5s"}`, time.Second, 0},
		{"numeric string", `{type: threshold, metric: latency, operator: ">", value: "1500"}`, time.Second, 0},
		{"percentage", `{type: percentage, metric: uptime_percent, operator: "<", value: 99}`, time.Second, 0},
		{"control: float", `{type: threshold, metric: latency, operator: ">", value: 500.5}`, time.Second, 1},
		{"control: threshold", `{type: threshold, metric: latency, operator: ">", threshold: 2000}`, time.Second, 0},
		{"documented metric name", `{type: threshold, metric: tls_days_until_expiry, operator: "<", value: 14}`, time.Second, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cond core.AlertCondition
			if err := yaml.Unmarshal([]byte(tc.condition), &cond); err != nil {
				t.Fatal(err)
			}
			m, _ := ruleManager(t, conditions(cond))
			m.ProcessJudgment(shop, core.SoulAlive, slowCheck(tc.duration))
			if n := len(drainQueue(m)); n != tc.want {
				t.Errorf("alerts = %d, want %d", n, tc.want)
			}
		})
	}
}

// The user manual: "A service that is still down when the window ends alerts
// at its next check."
func TestOutageDuringMaintenanceAlertsAfterTheWindow(t *testing.T) {
	for name, cond := range map[string]core.AlertCondition{
		"status_change":        {Type: "status_change", From: "alive", To: "dead"},
		"consecutive_failures": {Type: "consecutive_failures", Threshold: 3},
	} {
		t.Run(name, func(t *testing.T) {
			m, st := ruleManager(t, conditions(cond))
			window := func(active bool) {
				now := time.Now()
				st.maintenance = []*core.MaintenanceWindow{{ID: "w", Enabled: active, StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}}
			}
			dead := func() *core.Judgment { return &core.Judgment{Status: core.SoulDead, Message: "down"} }
			m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Second))
			window(true)
			m.ProcessJudgment(shop, core.SoulAlive, dead())
			m.ProcessJudgment(shop, core.SoulDead, dead())
			if n := len(drainQueue(m)); n != 0 {
				t.Fatalf("control: %d alerts during maintenance", n)
			}
			window(false)
			m.ProcessJudgment(shop, core.SoulDead, dead())
			if n := len(drainQueue(m)); n != 1 {
				t.Errorf("still down after the window: alerts = %d, want 1", n)
			}
			m.ProcessJudgment(shop, core.SoulDead, dead())
			if n := len(drainQueue(m)); n != 0 {
				t.Errorf("control: alerted again (%d)", n)
			}
		})
	}
	t.Run("control: outage known before the window", func(t *testing.T) {
		m, st := ruleManager(t, conditions(core.AlertCondition{Type: "status_change", From: "alive", To: "dead"}))
		m.ProcessJudgment(shop, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
		drainQueue(m)
		m.history.Entries = map[string]*core.AlertHistoryEntry{}
		now := time.Now()
		st.maintenance = []*core.MaintenanceWindow{{ID: "w", Enabled: true, StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}}
		m.ProcessJudgment(shop, core.SoulDead, &core.Judgment{Status: core.SoulDead})
		st.maintenance = nil
		m.ProcessJudgment(shop, core.SoulDead, &core.Judgment{Status: core.SoulDead})
		if n := len(drainQueue(m)); n != 0 {
			t.Errorf("alerts = %d, want 0", n)
		}
	})
}

// Those an outage was escalated to have to hear that it is over. PagerDuty
// otherwise keeps its incident open and adds the next outage to it silently.
func TestRecoveryReachesTheEscalatedChannels(t *testing.T) {
	stages := []core.EscalationStage{stage("oncall", "team"), stage("boss")}
	setup := func(m *Manager, to *inspector) {
		m.dispatchers[core.ChannelWebHook] = to
		for _, id := range []string{"team", "oncall", "boss"} {
			m.channels[id] = &core.AlertChannel{ID: id, Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
		}
		m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, AutoResolve: true, Channels: []string{"team"},
			Conditions: []core.AlertCondition{afterOneFailure}, Escalation: &core.EscalationPolicy{Stages: stages}}
	}
	outage := func(m *Manager, flush func()) {
		m.ProcessJudgment(shop, up, &core.Judgment{Status: down})
		flush()
		m.mu.Lock()
		for _, inc := range m.incidents {
			inc.StartedAt = time.Now().Add(-2 * time.Minute)
		}
		m.mu.Unlock()
		m.checkEscalations()
		flush()
		m.ProcessJudgment(shop, down, &core.Judgment{Status: up})
		flush()
	}
	check := func(t *testing.T, got []string) {
		t.Helper()
		count := func(s string) int {
			n := 0
			for _, g := range got {
				if g == s {
					n++
				}
			}
			return n
		}
		if !slices.Contains(got, "oncall dead") {
			t.Fatalf("control: not escalated: %v", got)
		}
		if n := count("oncall alive"); n != 1 {
			t.Errorf("escalated channel heard of the recovery %d times, want 1: %v", n, got)
		}
		if n := count("team alive"); n != 1 {
			t.Errorf("control: the rule's channel heard %d times, want 1: %v", n, got)
		}
		if n := count("boss alive"); n != 0 {
			t.Errorf("control: a stage never reached was told: %v", got)
		}
	}
	t.Run("single server", func(t *testing.T) {
		db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		m, to := NewManager(nil, newTestLogger()), &inspector{}
		m.SetDeliveryOutbox(db)
		setup(m, to)
		outage(m, m.flushOutbox)
		check(t, to.got)
	})
	t.Run("queue", func(t *testing.T) {
		m, to := NewManager(nil, newTestLogger()), &inspector{}
		setup(m, to)
		outage(m, func() {
			for _, e := range drainQueue(m) {
				m.dispatch(e)
			}
		})
		check(t, to.got)
	})
}

// docs/API.md and openapi.yaml offer both types; the API refused them.
func TestDocumentedConditionTypesWork(t *testing.T) {
	t.Run("degraded", func(t *testing.T) {
		m, _ := ruleManager(t, conditions(core.AlertCondition{Type: "degraded"}))
		m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Second))
		if n := len(drainQueue(m)); n != 0 {
			t.Fatalf("control: %d alerts for a healthy check", n)
		}
		m.ProcessJudgment(shop, core.SoulAlive, &core.Judgment{Status: core.SoulDegraded})
		if n := len(drainQueue(m)); n != 1 {
			t.Errorf("alerts = %d, want 1", n)
		}
	})
	t.Run("recovery", func(t *testing.T) {
		m, _ := ruleManager(t, conditions(core.AlertCondition{Type: "recovery"}))
		m.ProcessJudgment(shop, core.SoulDead, slowCheck(time.Second))
		if n := len(drainQueue(m)); n != 1 {
			t.Errorf("notices = %d, want 1", n)
		}
	})
}

// A notice that a monitor is back is not a problem: it opened an incident on a
// healthy monitor, which nothing closes and status page visitors were mailed.
func TestRecoveryNoticeOpensNoIncident(t *testing.T) {
	m, _ := ruleManager(t, conditions(
		core.AlertCondition{Type: "status_change", From: "dead", To: "alive"},
		core.AlertCondition{Type: "consecutive_failures", Threshold: 1}))
	m.ProcessJudgment(shop, core.SoulDead, slowCheck(time.Second))
	if n := len(drainQueue(m)); n != 1 {
		t.Fatalf("control: notices = %d, want 1", n)
	}
	if open := m.ListActiveIncidents(); len(open) != 0 {
		t.Errorf("a healthy monitor has an open incident (%s)", open[0].Events[0].Status)
	}
	m.ProcessJudgment(shop, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	if n := len(m.ListActiveIncidents()); n != 1 {
		t.Errorf("control: incidents while down = %d, want 1", n)
	}
}

type historyStorage struct {
	*mockAlertStorage
	history []*core.Judgment
}

func (h *historyStorage) ListAlertJudgments(_, _ string, start, end time.Time) ([]*core.Judgment, error) {
	var out []*core.Judgment
	for _, j := range h.history {
		if !j.Timestamp.Before(start) && !j.Timestamp.After(end) {
			out = append(out, j)
		}
	}
	return out, nil
}

// The baseline was read from alert events, which nothing stores. Without one
// the condition fired on every check.
func TestAnomalyComparesWithTheCheckHistory(t *testing.T) {
	now := time.Now()
	st := &historyStorage{mockAlertStorage: &mockAlertStorage{}}
	m := NewManager(st, newTestLogger())
	cond := core.AlertCondition{Type: "anomaly", Metric: "latency", AnomalyStdDev: 3}
	fires := func(ms int) bool {
		return m.checkAnomaly(cond, &core.Judgment{ID: "now", SoulID: "s", Status: core.SoulAlive, Timestamp: now, Duration: time.Duration(ms) * time.Millisecond})
	}
	if fires(100) {
		t.Error("fired on an ordinary check without any history")
	}
	for i := 1; i <= 30; i++ {
		st.history = append(st.history, &core.Judgment{ID: "old", SoulID: "s", WorkspaceID: "default", Status: core.SoulAlive,
			Timestamp: now.Add(-time.Duration(i) * time.Minute), Duration: time.Duration(95+i%10) * time.Millisecond})
	}
	if fires(100) {
		t.Error("fired on an ordinary check")
	}
	if !fires(5000) {
		t.Error("control: did not fire on a check 50 times slower")
	}
}

// A rule without a number of failures alerted on healthy checks.
func TestConsecutiveFailuresWithoutThresholdNeedsAFailure(t *testing.T) {
	m, _ := ruleManager(t, conditions(core.AlertCondition{Type: "consecutive_failures"}))
	m.ProcessJudgment(shop, core.SoulAlive, slowCheck(time.Millisecond))
	if n := len(drainQueue(m)); n != 0 {
		t.Errorf("a healthy check sent %d alerts", n)
	}
	m.ProcessJudgment(shop, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	if n := len(drainQueue(m)); n != 1 {
		t.Errorf("control: alerts for a failure = %d, want 1", n)
	}
}

// The dashboard describes an empty side of a status change as "any".
func TestStatusChangeFromAny(t *testing.T) {
	m, _ := ruleManager(t, conditions(core.AlertCondition{Type: "status_change", To: "dead"}))
	m.ProcessJudgment(shop, core.SoulDegraded, &core.Judgment{Status: core.SoulDead})
	if n := len(drainQueue(m)); n != 1 {
		t.Errorf("degraded to dead: alerts = %d, want 1", n)
	}
	m.history.Entries = map[string]*core.AlertHistoryEntry{}
	m.ProcessJudgment(shop, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	if n := len(drainQueue(m)); n != 0 {
		t.Errorf("control: no change, but %d alerts", n)
	}
}

// An escalated certificate warning said the monitor was down.
func TestEscalationNamesTheStateOfTheMonitor(t *testing.T) {
	for _, status := range []core.SoulStatus{core.SoulDegraded, core.SoulDead} {
		m, to := NewManager(nil, newTestLogger()), &inspector{}
		m.dispatchers[core.ChannelWebHook] = to
		m.channels["boss"] = &core.AlertChannel{ID: "boss", Type: core.ChannelWebHook, Enabled: true}
		withEscalation(m, stage("boss"))
		m.incidents["i"].Events = []core.AlertEvent{{Status: status, Message: "x"}}
		m.checkEscalations()
		if want := "boss " + string(status); !slices.Equal(to.got, []string{want}) {
			t.Errorf("sent %v, want %q", to.got, want)
		}
	}
}

// While a failure rate falls back below its limit, good checks alternate with
// bad ones: one outage, one alert.
func TestFailureRateOutageAlertsOnce(t *testing.T) {
	rule := conditions(core.AlertCondition{Type: "failure_rate", Threshold: 20})
	rule.AutoResolve, rule.Cooldown = true, core.Duration{Duration: time.Hour}
	m, _ := ruleManager(t, rule)
	at := time.Now().Add(-4 * time.Minute)
	judge := func(status core.SoulStatus) int {
		at = at.Add(10 * time.Second)
		m.ProcessJudgment(shop, core.SoulAlive, &core.Judgment{Status: status, Timestamp: at})
		return len(drainQueue(m))
	}
	if n := judge(core.SoulDead); n != 1 {
		t.Fatalf("control: outage alerts = %d, want 1", n)
	}
	if n := judge(core.SoulAlive); n != 0 {
		t.Errorf("a good check during the outage sent %d more alerts", n)
	}
	recovered := 0
	for range 6 {
		recovered += judge(core.SoulAlive)
	}
	if recovered != 1 {
		t.Errorf("control: recovery notices = %d, want 1", recovered)
	}
}

// A node that catches up through a snapshot is not told of incidents resolved
// meanwhile. It kept them open, escalated them and announced them again.
func TestResyncClosesIncidentsResolvedElsewhere(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(engineIncidents{&mockAlertStorage{}, db}, newTestLogger())
	for _, id := range []string{"over", "open", "unsaved"} {
		inc := core.Incident{ID: id, RuleID: "r", SoulID: id, WorkspaceID: "default", Status: core.IncidentOpen}
		mine := inc
		m.incidents[id] = &mine
		if id == "over" {
			inc.Status = core.IncidentResolved
		}
		if id != "unsaved" {
			if err := db.SaveIncident(&inc); err != nil {
				t.Fatal(err)
			}
		}
	}
	m.Resync()
	var open []string
	for _, inc := range m.ListActiveIncidents() {
		open = append(open, inc.ID)
	}
	slices.Sort(open)
	if !slices.Equal(open, []string{"open", "unsaved"}) {
		t.Errorf("open after resync = %v, want [open unsaved]", open)
	}
}

type engineIncidents struct {
	*mockAlertStorage
	db *storage.CobaltDB
}

func (e engineIncidents) GetIncident(id string) (*core.Incident, error) { return e.db.GetIncident(id) }
func (e engineIncidents) ListActiveIncidents() ([]*core.Incident, error) {
	return e.db.ListActiveIncidents()
}
