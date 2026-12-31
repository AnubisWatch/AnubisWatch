package alert

import (
	"context"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// fullDisk refuses every write while full is set, like the real store does.
type fullDisk struct {
	DeliveryOutbox
	full atomic.Bool
}

func (f *fullDisk) SavePendingAlertDelivery(d *core.PendingAlertDelivery) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.DeliveryOutbox.SavePendingAlertDelivery(d)
}
func (f *fullDisk) SavePendingAlertDeliveries(d []*core.PendingAlertDelivery) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.DeliveryOutbox.SavePendingAlertDeliveries(d)
}
func (f *fullDisk) SaveIncidentAndPendingAlertDeliveries(i *core.Incident, d []*core.PendingAlertDelivery) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.DeliveryOutbox.SaveIncidentAndPendingAlertDeliveries(i, d)
}
func (f *fullDisk) DeletePendingAlertDelivery(w, e, c string) error {
	if f.full.Load() {
		return syscall.ENOSPC
	}
	return f.DeliveryOutbox.DeletePendingAlertDelivery(w, e, c)
}

type sentLog struct {
	mu     sync.Mutex
	events []core.SoulStatus
	before func()
}

func (s *sentLog) Send(_ context.Context, event *core.AlertEvent, _ *core.AlertChannel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.before != nil {
		s.before()
	}
	s.events = append(s.events, event.Status)
	return nil
}
func (s *sentLog) Validate(map[string]any) error { return nil }
func (s *sentLog) list() []core.SoulStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.SoulStatus(nil), s.events...)
}

func fullDiskManager(t *testing.T) (*Manager, *fullDisk, *storage.CobaltDB, *sentLog) {
	t.Helper()
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, sent := &fullDisk{DeliveryOutbox: db}, &sentLog{}
	m := NewManager(nil, newTestLogger())
	m.dispatchers[core.ChannelWebHook] = sent
	m.SetDeliveryOutbox(KeepOnWriteFailure(store, newTestLogger()))
	m.channels["c"] = &core.AlertChannel{ID: "c", Enabled: true, Type: core.ChannelWebHook, WorkspaceID: "default"}
	m.rules["r"] = &core.AlertRule{ID: "r", Enabled: true, AutoResolve: true, Channels: []string{"c"}, Scope: core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{{Type: "consecutive_failures", Threshold: 1}}}
	return m, store, db, sent
}

// rounds runs the delivery loop's work n times.
func (m *Manager) rounds(n int) {
	for range n {
		m.startOutboxDeliveries()
		m.outboxSends.Wait()
	}
}

// Nothing was sent about a monitor that went down while the disk was full.
func TestOutageIsAnnouncedOnAFullDisk(t *testing.T) {
	m, store, db, sent := fullDiskManager(t)
	soul := &core.Soul{ID: "s", WorkspaceID: "default"}
	store.full.Store(true)
	for range 3 {
		m.ProcessJudgment(soul, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
		m.rounds(2)
	}
	if got := sent.list(); len(got) != 1 || got[0] != core.SoulDead {
		t.Fatalf("sent on a full disk: %v, want the outage once", got)
	}
	if len(m.ListActiveIncidents()) != 1 {
		t.Fatal("no open incident")
	}
	m.ProcessJudgment(soul, core.SoulDead, &core.Judgment{Status: core.SoulAlive})
	m.rounds(2)
	if got := sent.list(); len(got) != 2 || got[1] != core.SoulAlive {
		t.Fatalf("sent %v, want the recovery too", got)
	}

	// With space again the incident is stored as it is now, and nothing is
	// left to send.
	store.full.Store(false)
	m.outbox.(*keepingOutbox).nextTry = time.Time{}
	m.rounds(2)
	incidents, err := db.ListIncidents()
	if err != nil || len(incidents) != 1 || incidents[0].Status != core.IncidentResolved {
		t.Fatalf("stored incidents %+v, %v", incidents, err)
	}
	if items, err := db.ListPendingAlertDeliveries("default"); err != nil || len(items) != 0 || len(sent.list()) != 2 {
		t.Fatalf("left %+v, %v; sent %v", items, err, sent.list())
	}
}

// A notification stored before the disk filled up was sent every second,
// because it could not be removed.
func TestDeliveredNotificationIsNotRepeatedOnAFullDisk(t *testing.T) {
	m, store, db, sent := fullDiskManager(t)
	sent.before = func() { store.full.Store(true) }
	m.ProcessJudgment(&core.Soul{ID: "s", WorkspaceID: "default"}, core.SoulAlive, &core.Judgment{Status: core.SoulDead})
	m.rounds(5)
	if got := sent.list(); len(got) != 1 {
		t.Fatalf("sent %d times", len(got))
	}
	if items, _ := db.ListPendingAlertDeliveries("default"); len(items) != 1 {
		t.Fatalf("control: the record is not in the store: %+v", items)
	}
	store.full.Store(false)
	m.outbox.(*keepingOutbox).nextTry = time.Time{}
	m.rounds(2)
	if items, _ := db.ListPendingAlertDeliveries("default"); len(items) != 0 || len(sent.list()) != 1 {
		t.Fatalf("left %+v, sent %d", items, len(sent.list()))
	}
}
