package alert

import (
	"slices"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A channel that takes only critical alerts heard of an outage but not of its
// end, because a recovery is only information.
func TestSeverityFilterLetsTheRecoveryThrough(t *testing.T) {
	for _, c := range []struct {
		filter string
		want   []core.SoulStatus
	}{
		{"critical", []core.SoulStatus{core.SoulDead, core.SoulAlive}},
		{"warning", nil}, // control: neither
	} {
		db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		sent := &sentLog{}
		m := NewManager(nil, newTestLogger())
		m.dispatchers[core.ChannelWebHook] = sent
		m.SetDeliveryOutbox(db)
		m.channels["c"] = &core.AlertChannel{ID: "c", Enabled: true, Type: core.ChannelWebHook, WorkspaceID: "default",
			Filters: []core.AlertFilter{{Field: "severity", Operator: "eq", Value: c.filter}}}
		m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, AutoResolve: true, Channels: []string{"c"}, Severity: core.SeverityCritical,
			Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
		soul := &core.Soul{ID: "s", WorkspaceID: "default"}
		m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
		m.rounds(1)
		m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
		m.rounds(1)
		if got := sent.list(); !slices.Equal(got, c.want) {
			t.Errorf("filter %q: sent %v, want %v", c.filter, got, c.want)
		}
	}
}
