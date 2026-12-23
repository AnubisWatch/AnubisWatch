package storage

import (
	"os"
	"syscall"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestStatusChangeRetriesAfterRecoverableWALWriteFailure(t *testing.T) {
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := alert.NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	channel := &core.AlertChannel{ID: "c", Name: "webhook", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default", Config: map[string]any{"url": "https://8.8.8.8/hook"}}
	if err := m.RegisterChannel(channel); err != nil {
		t.Fatal(err)
	}
	rule := &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	if err := m.RegisterRule(rule); err != nil {
		t.Fatal(err)
	}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	original := walWriteSeam
	defer func() { walWriteSeam = original }()
	walWriteSeam = func(f *os.File, b []byte) (int, error) {
		n, _ := f.Write(b[:len(b)/2])
		return n, syscall.ENOSPC
	}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	walWriteSeam = original
	if m.GetStats().OutboxPersistFailed != 1 || len(m.ListIncidents()) != 0 {
		t.Fatal("WAL failure did not reject admission")
	}
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || len(m.ListIncidents()) != 1 {
		t.Fatalf("retry: pending=%+v incidents=%d err=%v", items, len(m.ListIncidents()), err)
	}
}
