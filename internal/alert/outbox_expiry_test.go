package alert

import (
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// channelLookup answers GetChannel; the outbox needs nothing else.
type channelLookup struct {
	AlertStorage
	err error
}

func (c channelLookup) GetChannel(string, string) (*core.AlertChannel, error) { return nil, c.err }

func newOutboxRig(t *testing.T) (*Manager, *storage.CobaltDB, *outboxDispatcher) {
	t.Helper()
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default",
		Config: map[string]any{"url": "https://old.example"}}
	d := &outboxDispatcher{calls: map[string]int{}, fail: map[string]bool{}}
	m.dispatchers[core.ChannelWebHook] = d
	return m, db, d
}

func admit(t *testing.T, m *Manager, id string, at time.Time) {
	t.Helper()
	rule := &core.AlertRule{ID: "r", Channels: []string{"c"}}
	if err := m.persistDelivery(rule, &core.AlertEvent{ID: id, RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.SoulDead, Timestamp: at}); err != nil {
		t.Fatal(err)
	}
}

func pendingIDs(t *testing.T, db *storage.CobaltDB) []string {
	t.Helper()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range items {
		ids = append(ids, item.Event.ID)
	}
	return ids
}

func TestOutboxDropsNotificationsOlderThanADay(t *testing.T) {
	m, db, d := newOutboxRig(t)
	admit(t, m, "old", time.Now().Add(-25*time.Hour))
	admit(t, m, "recent", time.Now().Add(-23*time.Hour))
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 0 || d.calls["c"] != 1 {
		t.Fatalf("pending=%v sent=%d; want only the recent one sent and nothing left", left, d.calls["c"])
	}
	if n := m.GetStats().OutboxPending; n != 0 {
		t.Fatalf("pending gauge = %d", n)
	}
}

func TestOutboxDropsOnlyConfirmedDeletedChannels(t *testing.T) {
	m, db, _ := newOutboxRig(t)
	admit(t, m, "e", time.Now())
	delete(m.channels, "c")

	m.storage = channelLookup{err: errors.New("disk error")}
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 1 {
		t.Fatalf("pending=%v; a channel that could not be read is not a deleted one", left)
	}
	m.storage = channelLookup{err: &core.NotFoundError{}}
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 0 {
		t.Fatalf("pending=%v after the channel was deleted", left)
	}
}

// Correcting a channel's address must not leave its next alerts waiting behind
// one that was meant for the old address.
func TestOutboxChangedChannelStillGetsNewAlerts(t *testing.T) {
	m, db, d := newOutboxRig(t)
	d.fail["c"] = true
	admit(t, m, "for-old-address", time.Now().Add(-time.Minute))
	m.flushOutbox()

	changed := *m.channels["c"]
	changed.Config = map[string]any{"url": "https://new.example"}
	m.channels["c"] = &changed
	d.fail["c"] = false
	admit(t, m, "new", time.Now())
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 1 || left[0] != "for-old-address" || d.calls["c"] != 2 {
		t.Fatalf("pending=%v calls=%d; want the new alert sent and only the old one kept", left, d.calls["c"])
	}
}

// Every cooldown of a long outage adds a reminder. A channel that was down
// meanwhile gets the latest one, and every change of status.
func TestOutboxSendsOnlyTheLatestReminder(t *testing.T) {
	m, db, d := newOutboxRig(t)
	add := func(id string, status core.SoulStatus, age time.Duration) {
		t.Helper()
		if err := m.persistDelivery(&core.AlertRule{ID: "r", Channels: []string{"c"}}, &core.AlertEvent{
			ID: id, RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: status, Timestamp: time.Now().Add(-age),
		}); err != nil {
			t.Fatal(err)
		}
	}
	d.fail["c"] = true
	add("down-1", core.SoulDead, 60*time.Minute)
	m.flushOutbox()
	add("down-2", core.SoulDead, 55*time.Minute)
	add("down-3", core.SoulDead, 50*time.Minute)
	add("up", core.SoulAlive, 45*time.Minute)
	add("down-again", core.SoulDead, 40*time.Minute)
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 3 {
		t.Fatalf("pending=%v; want down-3, up and down-again", left)
	}

	d.fail["c"] = false
	m.endChannelWaits()
	before := d.calls["c"]
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil {
		t.Fatal(err)
	}
	for i := range items {
		items[i].NextAttempt = time.Time{}
		if err := db.SavePendingAlertDelivery(&items[i]); err != nil {
			t.Fatal(err)
		}
	}
	m.flushOutbox()
	if left := pendingIDs(t, db); len(left) != 0 || d.calls["c"]-before != 3 {
		t.Fatalf("pending=%v sent=%d; want 3 sent and nothing left", left, d.calls["c"]-before)
	}
}

// Alerts that were never tried are all sent, also with a very short cooldown.
func TestOutboxKeepsUntriedAlerts(t *testing.T) {
	m, _, d := newOutboxRig(t)
	admit(t, m, "a", time.Now().Add(-2*time.Second))
	admit(t, m, "b", time.Now().Add(-time.Second))
	m.flushOutbox()
	if d.calls["c"] != 2 {
		t.Fatalf("sent=%d, want 2", d.calls["c"])
	}
}
