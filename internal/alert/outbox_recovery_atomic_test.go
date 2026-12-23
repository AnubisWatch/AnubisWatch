package alert

import (
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

type failRecoveryOutbox struct{ DeliveryOutbox }

type blockedAckStore struct {
	*mockAlertStorage
	db      *storage.CobaltDB
	entered chan struct{}
	release chan struct{}
}

func (s *blockedAckStore) SaveIncidentDurable(incident *core.Incident) error {
	close(s.entered)
	<-s.release
	return s.db.SaveIncident(incident)
}

func (f failRecoveryOutbox) SaveIncidentAndPendingAlertDeliveries(*core.Incident, []*core.PendingAlertDelivery) error {
	return errors.New("injected write failure")
}

func TestRecoveryCommitFailureKeepsIncidentOpenAndRetries(t *testing.T) {
	cfg := core.StorageConfig{Path: t.TempDir()}
	db, err := storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	incident := &core.Incident{ID: "incident", RuleID: "rule", SoulID: "soul", WorkspaceID: "default", Status: core.IncidentOpen}
	if err := db.SaveIncident(incident); err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.incidents[incident.ID] = incident
	m.channels["channel"] = &core.AlertChannel{ID: "channel", Enabled: true, Type: core.ChannelWebHook, WorkspaceID: "default"}
	m.rules["rule"] = &core.AlertRule{ID: "rule", Enabled: true, AutoResolve: true, Channels: []string{"channel"}, Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	soul := &core.Soul{ID: "soul", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
	if len(m.ListActiveIncidents()) != 1 || m.GetStats().OutboxPersistFailed != 1 {
		t.Fatal("failed write resolved incident or was not counted")
	}
	stored, err := db.GetIncident("incident")
	if err != nil || stored.Status != core.IncidentOpen {
		t.Fatalf("stored incident after failed write: %+v, %v", stored, err)
	}
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 0 {
		t.Fatalf("failed write created delivery: %+v, %v", items, err)
	}
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulAlive})
	if len(m.ListActiveIncidents()) != 0 {
		t.Fatal("retry did not resolve incident")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stored, err = db.GetIncident("incident")
	if err != nil || stored.Status != core.IncidentResolved {
		t.Fatalf("stored incident after retry: %+v, %v", stored, err)
	}
	items, err = db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].Event.Status != core.SoulAlive {
		t.Fatalf("persisted recovery delivery: %+v, %v", items, err)
	}
}

func TestRecoveryWaitsForInFlightAcknowledgement(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	incident := &core.Incident{ID: "i", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.IncidentOpen}
	if err := db.SaveIncident(incident); err != nil {
		t.Fatal(err)
	}
	store := &blockedAckStore{mockAlertStorage: &mockAlertStorage{}, db: db, entered: make(chan struct{}), release: make(chan struct{})}
	m := NewManager(store, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.incidents[incident.ID] = incident
	m.channels["c"] = &core.AlertChannel{ID: "c", Enabled: true, Type: core.ChannelWebHook, WorkspaceID: "default"}
	rule := &core.AlertRule{ID: "r", Enabled: true, AutoResolve: true, Channels: []string{"c"}, Scope: core.RuleScope{Type: "all"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	m.rules[rule.ID] = rule
	ackDone := make(chan error, 1)
	go func() { ackDone <- m.AcknowledgeIncident("i", "operator", "default") }()
	<-store.entered
	recoveryDone := make(chan struct{})
	go func() {
		m.ProcessJudgment(&core.Soul{ID: "s", WorkspaceID: "default"}, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
		close(recoveryDone)
	}()
	select {
	case <-recoveryDone:
		t.Fatal("recovery passed an in-flight acknowledgement")
	case <-time.After(50 * time.Millisecond):
	}
	close(store.release)
	if err := <-ackDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-recoveryDone:
	case <-time.After(5 * time.Second):
		t.Fatal("recovery did not finish")
	}
	stored, err := db.GetIncident("i")
	if err != nil || stored.Status != core.IncidentResolved || stored.AckedBy != "operator" {
		t.Fatalf("stored incident = %+v, %v", stored, err)
	}
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 {
		t.Fatalf("recovery deliveries = %+v, %v", items, err)
	}
}
