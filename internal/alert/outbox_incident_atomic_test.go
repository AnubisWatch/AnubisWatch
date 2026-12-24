package alert

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

type rejectRuleUpdateStore struct{ *mockAlertStorage }

func (*rejectRuleUpdateStore) SaveRule(*core.AlertRule) error {
	return errors.New("injected rule save failure")
}

type blockedAdmissionFailure struct {
	DeliveryOutbox
	entered chan struct{}
	release chan struct{}
}

func (b blockedAdmissionFailure) SaveIncidentAndPendingAlertDeliveries(*core.Incident, []*core.PendingAlertDelivery) error {
	close(b.entered)
	<-b.release
	return errors.New("injected admission failure")
}

func TestIncidentOutboxCommitFailureAndRetry(t *testing.T) {
	cfg := core.StorageConfig{Path: t.TempDir()}
	db, err := storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Cooldown: core.Duration{Duration: time.Hour}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	soul := &core.Soul{ID: "s", WorkspaceID: "default", Name: "API"}
	judgment := &core.Judgment{Status: core.SoulDead, Message: "unavailable"}
	m.ProcessJudgment(soul, core.SoulAlive, judgment)
	if len(m.ListIncidents()) != 0 || m.GetStats().OutboxPersistFailed != 1 {
		t.Fatal("failed admission published an incident or was not counted")
	}
	if len(m.history.Entries) != 0 {
		t.Fatal("failed admission kept dedup reservation")
	}
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 0 {
		t.Fatalf("failed admission wrote deliveries: %+v, %v", items, err)
	}
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulDead, judgment)
	incidents := m.ListIncidents()
	if len(incidents) != 1 || incidents[0].Status != core.IncidentOpen {
		t.Fatalf("retry incidents: %+v", incidents)
	}
	incidentID := incidents[0].ID
	// Another failure during the cooldown is recorded without another delivery,
	// once.
	changed := &core.Judgment{Status: core.SoulDead, Message: "refused"}
	m.ProcessJudgment(soul, core.SoulDead, judgment)
	m.ProcessJudgment(soul, core.SoulDead, changed)
	m.ProcessJudgment(soul, core.SoulDead, changed)
	if got := len(m.ListIncidents()[0].Events); got != 2 {
		t.Fatalf("incident event count = %d, want 2", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stored, err := db.GetIncident(incidentID)
	if err != nil || stored.Status != core.IncidentOpen || len(stored.Events) != 2 {
		t.Fatalf("stored incident: %+v, %v", stored, err)
	}
	items, err = db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].Event.Status != core.SoulDead {
		t.Fatalf("pending deliveries: %+v, %v", items, err)
	}
}

func TestIncidentOutboxRecoversAfterAbruptExit(t *testing.T) {
	const env = "ANUBIS_ATOMIC_INCIDENT_EXIT_TEST"
	if dir := os.Getenv(env); dir != "" {
		db, err := storage.NewEngine(core.StorageConfig{Path: dir}, newTestLogger())
		if err != nil {
			os.Exit(2)
		}
		m := NewManager(nil, newTestLogger())
		m.SetDeliveryOutbox(db)
		m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
		m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
		m.ProcessJudgment(&core.Soul{ID: "s", WorkspaceID: "default"}, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
		if len(m.ListIncidents()) != 1 || m.GetStats().OutboxPersistFailed != 0 {
			os.Exit(3)
		}
		os.Exit(0) // simulate termination without closing storage
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestIncidentOutboxRecoversAfterAbruptExit$")
	cmd.Env = append(os.Environ(), env+"="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v: %s", err, output)
	}
	db, err := storage.NewEngine(core.StorageConfig{Path: dir}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	incidents, err := db.ListActiveIncidents()
	if err != nil || len(incidents) != 1 || incidents[0].SoulID != "s" {
		t.Fatalf("incidents after exit: %+v, %v", incidents, err)
	}
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].Event.SoulID != "s" {
		t.Fatalf("deliveries after exit: %+v, %v", items, err)
	}
}

func TestStatusChangeAdmissionRetriesOnlyWhileStatusRemains(t *testing.T) {
	for _, tc := range []struct {
		name string
		next core.SoulStatus
		want int
	}{
		{"same status retries", core.SoulDead, 1},
		{"recovery cancels stale failure", core.SoulAlive, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			m := NewManager(nil, newTestLogger())
			m.SetDeliveryOutbox(failRecoveryOutbox{db})
			m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
			m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
			soul := &core.Soul{ID: "s", WorkspaceID: "default"}
			m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
			if len(m.ListIncidents()) != 0 || m.GetStats().OutboxPersistFailed != 1 {
				t.Fatal("failed admission unexpectedly succeeded")
			}
			if stats := m.GetStats(); stats.TransitionRetriesPending != 1 || stats.TransitionRetriesCapacity != transitionRetryLimit {
				t.Fatalf("retry metrics before retry: %+v", stats)
			}
			m.outbox = db
			m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: tc.next})
			items, err := db.ListPendingAlertDeliveries("default")
			if err != nil || len(items) != tc.want {
				t.Fatalf("deliveries = %+v, want %d, error %v", items, tc.want, err)
			}
			if len(m.ListIncidents()) != tc.want {
				t.Fatalf("incidents = %d, want %d", len(m.ListIncidents()), tc.want)
			}
			if stats := m.GetStats(); stats.TransitionRetriesPending != 0 {
				t.Fatalf("retry metrics after retry: %+v", stats)
			}
		})
	}
}

func TestStatusChangeRetryDiscardedWhenRuleReplaced(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	rule := &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	if err := m.RegisterRule(rule); err != nil {
		t.Fatal(err)
	}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	if len(m.failedTransitions) != 1 {
		t.Fatal("missing failed transition")
	}
	replacement := *rule
	if err := m.RegisterRule(&replacement); err != nil {
		t.Fatal(err)
	}
	if len(m.failedTransitions) != 0 {
		t.Fatal("rule update retained an old transition")
	}
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	if len(m.ListIncidents()) != 0 {
		t.Fatal("old transition fired after rule replacement")
	}
}

func TestFailedRuleUpdateKeepsStatusChangeRetry(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &rejectRuleUpdateStore{&mockAlertStorage{channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{}, incidents: map[string]*core.Incident{}}}
	m := NewManager(store, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	rule := &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	m.rules[rule.ID] = rule
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	replacement := *rule
	if err := m.RegisterRule(&replacement); err == nil {
		t.Fatal("expected rule save failure")
	}
	if len(m.failedTransitions) != 1 || m.rules["r"] != rule {
		t.Fatal("failed rule update lost prior state")
	}
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 {
		t.Fatalf("pending=%+v, err=%v", items, err)
	}
}

func TestStatusChangeRetryDoesNotCrossAnotherStatusCycle(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	if len(m.failedTransitions) != 1 {
		t.Fatal("missing failed transition")
	}
	// Simulate later observations arriving while the failed write was in
	// flight: returning to dead must not revive the old transition.
	m.noteWorkspaceStatus("default", "s", core.SoulAlive)
	m.noteWorkspaceStatus("default", "s", core.SoulDead)
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	if len(m.ListIncidents()) != 0 || len(m.failedTransitions) != 0 {
		t.Fatal("stale transition crossed a later status cycle")
	}
}

func TestLateAdmissionFailureDoesNotRestoreStaleTransition(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	rule := &core.AlertRule{ID: "r"}
	m.rules[rule.ID] = rule
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	generation := m.noteWorkspaceStatus("default", soul.ID, core.SoulDead)
	m.noteWorkspaceStatus("default", soul.ID, core.SoulAlive)
	m.noteWorkspaceStatus("default", soul.ID, core.SoulDead)
	m.rememberFailedTransition(rule, soul, &core.AlertEvent{PrevStatus: core.SoulAlive, Status: core.SoulDead}, generation)
	if len(m.failedTransitions) != 0 {
		t.Fatal("late failure restored an older status transition")
	}
}

func TestForgetSoulTransitionRetriesIsScopedAndFencesLateFailure(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{})
	rule := &core.AlertRule{ID: "r"}
	m.rules[rule.ID] = rule
	soul := &core.Soul{ID: "s", WorkspaceID: "workspace-a"}
	generation := m.noteWorkspaceStatus(soul.WorkspaceID, soul.ID, core.SoulDead)
	event := &core.AlertEvent{PrevStatus: core.SoulAlive, Status: core.SoulDead}
	m.rememberFailedTransition(rule, soul, event, generation)
	other := transitionRetryKey{workspace: "workspace-b", soul: "s", rule: "r"}
	m.failedTransitions[other] = transitionRetry{rule: rule}
	m.ForgetSoulTransitionRetries(soul.WorkspaceID, soul.ID)
	if _, ok := m.failedTransitions[retryKey(rule, soul)]; ok {
		t.Fatal("removed soul's retry remains")
	}
	if _, ok := m.failedTransitions[other]; !ok {
		t.Fatal("another workspace's retry was removed")
	}
	m.rememberFailedTransition(rule, soul, event, generation)
	if _, ok := m.failedTransitions[retryKey(rule, soul)]; ok {
		t.Fatal("late failure restored removed retry")
	}
	otherGeneration := m.noteWorkspaceStatus("workspace-b", "s", core.SoulDead)
	m.ForgetSoulTransitionRetries("workspace-a", "s")
	if m.statusSince["s"].Generation != otherGeneration {
		t.Fatal("removing one workspace changed another workspace's status generation")
	}
}

func TestForgetSoulRacingFailedAdmissionDoesNotRestoreRetry(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blocked := blockedAdmissionFailure{DeliveryOutbox: db, entered: make(chan struct{}), release: make(chan struct{})}
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(blocked)
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	done := make(chan struct{})
	go func() {
		m.ProcessJudgment(&core.Soul{ID: "s", WorkspaceID: "default"}, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
		close(done)
	}()
	<-blocked.entered
	forgotten := make(chan struct{})
	go func() { m.ForgetSoulTransitionRetries("default", "s"); close(forgotten) }()
	close(blocked.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("admission did not finish")
	}
	select {
	case <-forgotten:
	case <-time.After(5 * time.Second):
		t.Fatal("forget did not finish")
	}
	if stats := m.GetStats(); stats.TransitionRetriesPending != 0 {
		t.Fatalf("retry recreated after removal: %+v", stats)
	}
}

func TestForgetSoulKeepsCommittedOutboxDeliveries(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	delivery := &core.PendingAlertDelivery{Event: core.AlertEvent{ID: "e", SoulID: "s", WorkspaceID: "default"}, ChannelID: "c"}
	if err := db.SavePendingAlertDelivery(delivery); err != nil {
		t.Fatal(err)
	}
	m.ForgetSoulTransitionRetries("default", "s")
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].Event.ID != "e" {
		t.Fatalf("committed deliveries after unassignment: %+v, %v", items, err)
	}
}

func TestMaintenanceRecoveryDiscardsStatusChangeRetry(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &mockAlertStorage{channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{}, incidents: map[string]*core.Incident{}}
	m := NewManager(store, newTestLogger())
	m.SetDeliveryOutbox(failRecoveryOutbox{db})
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	rule := &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	if err := m.RegisterRule(rule); err != nil {
		t.Fatal(err)
	}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	now := time.Now().UTC()
	store.maintenance = []*core.MaintenanceWindow{{ID: "w", Enabled: true, WorkspaceID: "default", StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}}
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
	if len(m.failedTransitions) != 0 {
		t.Fatal("recovery during maintenance retained a stale failure")
	}
	store.maintenance = nil
	m.outbox = db
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	if len(m.ListIncidents()) != 0 {
		t.Fatal("stale failure was replayed after maintenance")
	}
}

func TestStatusChangeRetryAfterChannelPreparationFailure(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	channel := &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default", Config: map[string]any{"invalid": func() {}}}
	m.channels[channel.ID] = channel
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, Scope: core.RuleScope{Type: "all"}, Channels: []string{"c"}, Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}}}
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	if len(m.failedTransitions) != 1 || m.GetStats().OutboxPersistFailed != 1 {
		t.Fatal("preparation failure was not retained for retry")
	}
	updated := *channel
	updated.Config = map[string]any{"url": "https://example.com"}
	m.channels[channel.ID] = &updated
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulDead})
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || len(m.failedTransitions) != 0 {
		t.Fatalf("deliveries=%+v retries=%d err=%v", items, len(m.failedTransitions), err)
	}
}

func TestStatusChangeRetryCapacityIsBounded(t *testing.T) {
	m := NewManager(nil, newTestLogger())
	rule := &core.AlertRule{ID: "r"}
	m.rules[rule.ID] = rule
	m.failedTransitions = make(map[transitionRetryKey]transitionRetry, transitionRetryLimit)
	for i := 0; i < transitionRetryLimit; i++ {
		m.failedTransitions[transitionRetryKey{soul: fmt.Sprintf("s%d", i)}] = transitionRetry{}
	}
	soul := &core.Soul{ID: "new", WorkspaceID: "default"}
	generation := m.noteWorkspaceStatus("default", soul.ID, core.SoulDead)
	m.rememberFailedTransition(rule, soul, &core.AlertEvent{PrevStatus: core.SoulAlive, Status: core.SoulDead}, generation)
	if len(m.failedTransitions) != transitionRetryLimit {
		t.Fatalf("retry count = %d, want %d", len(m.failedTransitions), transitionRetryLimit)
	}
	if _, ok := m.failedTransitions[retryKey(rule, soul)]; ok {
		t.Fatal("accepted transition above capacity")
	}
	if got := m.GetStats().TransitionRetriesDropped; got != 1 {
		t.Fatalf("dropped retries = %d, want 1", got)
	}
	// Updating a retry already occupying a slot must not count as a drop.
	existing := &core.Soul{ID: "s0", WorkspaceID: "default"}
	m.failedTransitions[retryKey(rule, existing)] = transitionRetry{}
	delete(m.failedTransitions, transitionRetryKey{soul: "s0"})
	generation = m.noteWorkspaceStatus("default", existing.ID, core.SoulDead)
	m.rememberFailedTransition(rule, existing, &core.AlertEvent{PrevStatus: core.SoulAlive, Status: core.SoulDead}, generation)
	if got := m.GetStats().TransitionRetriesDropped; got != 1 {
		t.Fatalf("updating existing retry changed dropped count to %d", got)
	}
}
