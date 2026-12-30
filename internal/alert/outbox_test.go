package alert

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// flushOutbox delivers what is due and waits for it.
func (m *Manager) flushOutbox() {
	m.startOutboxDeliveries()
	m.outboxSends.Wait()
}

// endChannelWaits lets channels that failed be tried again at once.
func (m *Manager) endChannelWaits() {
	m.outboxMu.Lock()
	defer m.outboxMu.Unlock()
	for key, health := range m.channelHealth {
		health.next = time.Time{}
		m.channelHealth[key] = health
	}
}

type outboxDispatcher struct {
	mu       sync.Mutex
	calls    map[string]int
	fail     map[string]bool
	statuses []core.SoulStatus
}

func (d *outboxDispatcher) Validate(map[string]any) error { return nil }
func (d *outboxDispatcher) Send(_ context.Context, event *core.AlertEvent, ch *core.AlertChannel) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls[ch.ID]++
	d.statuses = append(d.statuses, event.Status)
	if d.fail[ch.ID] {
		return errors.New("temporary failure")
	}
	return nil
}

func TestOutboxRestartAndPerChannelCompletion(t *testing.T) {
	cfg := core.StorageConfig{Path: t.TempDir()}
	db, err := storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	channels := map[string]*core.AlertChannel{
		"a": {ID: "a", Name: "a", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"},
		"b": {ID: "b", Name: "b", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"},
	}
	rule := &core.AlertRule{ID: "r", Name: "r", Channels: []string{"a", "b"}}
	event := &core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.SoulDead, Timestamp: time.Now()}
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels = channels
	m.enqueueAlert(rule, event)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = storage.NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m = NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels = channels
	dispatcher := &outboxDispatcher{calls: map[string]int{}, fail: map[string]bool{"b": true}}
	m.dispatchers[core.ChannelWebHook] = dispatcher
	m.flushOutbox()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].ChannelID != "b" || items[0].Attempts != 1 {
		t.Fatalf("pending after partial success: %+v %v", items, err)
	}
	if dispatcher.calls["a"] != 1 || dispatcher.calls["b"] != 1 {
		t.Fatalf("calls: %v", dispatcher.calls)
	}
	if m.GetStats().OutboxPending != 1 {
		t.Fatalf("pending gauge = %d, want 1", m.GetStats().OutboxPending)
	}
	dispatcher.fail["b"] = false
	m.endChannelWaits()
	items[0].NextAttempt = time.Time{}
	if err := db.SavePendingAlertDelivery(&items[0]); err != nil {
		t.Fatal(err)
	}
	m.flushOutbox()
	items, err = db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 0 || dispatcher.calls["a"] != 1 || dispatcher.calls["b"] != 2 {
		t.Fatalf("retry pending=%+v calls=%v err=%v", items, dispatcher.calls, err)
	}
	if m.GetStats().OutboxPending != 0 {
		t.Fatalf("pending gauge = %d, want 0", m.GetStats().OutboxPending)
	}
}

func TestOutboxFencesChangedDestination(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	ch := &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default", Config: map[string]any{"url": "https://old.example"}}
	m.channels[ch.ID] = ch
	rule := &core.AlertRule{ID: "r", Channels: []string{"c"}}
	m.enqueueAlert(rule, &core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", WorkspaceID: "default"})
	replacement := *ch
	replacement.Config = map[string]any{"url": "https://new.example"}
	m.channels[ch.ID] = &replacement
	dispatcher := &outboxDispatcher{calls: map[string]int{}, fail: map[string]bool{}}
	m.dispatchers[core.ChannelWebHook] = dispatcher
	m.flushOutbox()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || dispatcher.calls["c"] != 0 {
		t.Fatalf("pending=%+v calls=%v err=%v", items, dispatcher.calls, err)
	}
}

func TestOutboxFailedAdmissionReleasesDedup(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	rule := &core.AlertRule{ID: "r", Channels: []string{"c"}}
	event := &core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.SoulDead}
	m.enqueueAlert(rule, event)
	if m.GetStats().OutboxPersistFailed != 1 || len(m.history.Entries) != 0 {
		t.Fatal("failed admission retained dedup or was not counted")
	}
}

func TestOutboxWorkerReplaysAfterEnable(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ch := &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	writer := NewManager(nil, newTestLogger())
	writer.SetDeliveryOutbox(db)
	writer.channels[ch.ID] = ch
	writer.enqueueAlert(&core.AlertRule{ID: "r", Channels: []string{"c"}}, &core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", WorkspaceID: "default"})
	reader := NewManager(nil, newTestLogger())
	reader.SetDeliveryOutbox(db)
	reader.channels[ch.ID] = ch
	dispatcher := &recordingDispatcher{}
	reader.dispatchers[core.ChannelWebHook] = dispatcher
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	defer reader.Stop()
	reader.EnableDeliveryOutbox()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		items, err := db.ListPendingAlertDeliveries("default")
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 0 {
			dispatcher.mu.Lock()
			count := len(dispatcher.sent)
			dispatcher.mu.Unlock()
			if count != 1 {
				t.Fatalf("delivered %d times, want 1", count)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("outbox worker did not replay pending notification")
}

func TestOutboxKeepsRecoveryBehindFailedDelivery(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	ch := &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	m.channels[ch.ID] = ch
	rule := &core.AlertRule{ID: "r", Channels: []string{"c"}}
	now := time.Now()
	if err := m.persistDelivery(rule, &core.AlertEvent{ID: "failure", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.SoulDead, Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	if err := m.persistDelivery(rule, &core.AlertEvent{ID: "recovery", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.SoulAlive, Timestamp: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	d := &outboxDispatcher{calls: map[string]int{}, fail: map[string]bool{"c": true}}
	m.dispatchers[core.ChannelWebHook] = d
	m.flushOutbox()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 2 || d.calls["c"] != 1 {
		t.Fatalf("pending=%+v calls=%v err=%v", items, d.calls, err)
	}
	for i := range items {
		if items[i].Event.ID == "failure" {
			items[i].NextAttempt = time.Time{}
			if err := db.SavePendingAlertDelivery(&items[i]); err != nil {
				t.Fatal(err)
			}
		}
	}
	d.fail["c"] = false
	m.endChannelWaits()
	m.flushOutbox()
	items, err = db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 0 || d.calls["c"] != 3 {
		t.Fatalf("pending=%+v calls=%v err=%v", items, d.calls, err)
	}
	if d.statuses[0] != core.SoulDead || d.statuses[1] != core.SoulDead || d.statuses[2] != core.SoulAlive {
		t.Fatalf("unexpected delivery order: %v", d.statuses)
	}
}

func TestOutboxReplaysAfterAbruptProcessExit(t *testing.T) {
	const env = "ANUBIS_OUTBOX_MANAGER_EXIT_TEST"
	channel := &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	if dir := os.Getenv(env); dir != "" {
		db, err := storage.NewEngine(core.StorageConfig{Path: dir}, newTestLogger())
		if err != nil {
			os.Exit(2)
		}
		m := NewManager(nil, newTestLogger())
		m.SetDeliveryOutbox(db)
		m.channels[channel.ID] = channel
		m.enqueueAlert(&core.AlertRule{ID: "r", Channels: []string{"c"}}, &core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", WorkspaceID: "default"})
		if m.GetStats().OutboxPersistFailed != 0 {
			os.Exit(3)
		}
		os.Exit(0)
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestOutboxReplaysAfterAbruptProcessExit$")
	cmd.Env = append(os.Environ(), env+"="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v: %s", err, output)
	}
	db, err := storage.NewEngine(core.StorageConfig{Path: dir}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels[channel.ID] = channel
	d := &outboxDispatcher{calls: map[string]int{}, fail: map[string]bool{}}
	m.dispatchers[core.ChannelWebHook] = d
	m.flushOutbox()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 0 || d.calls["c"] != 1 {
		t.Fatalf("pending=%+v calls=%v err=%v", items, d.calls, err)
	}
}

// hangingDispatcher never gets an answer from the "down" channel.
type hangingDispatcher struct {
	delivered chan string
	release   chan struct{}
}

func (d *hangingDispatcher) Validate(map[string]any) error { return nil }
func (d *hangingDispatcher) Send(ctx context.Context, event *core.AlertEvent, ch *core.AlertChannel) error {
	if ch.ID == "down" {
		select {
		case <-ctx.Done():
		case <-d.release:
		}
		return errors.New("no answer")
	}
	d.delivered <- event.SoulID
	return nil
}

// A destination that does not answer used to hold up every other channel for
// the delivery timeout, once per notification waiting for it.
func TestOutboxDeadChannelDoesNotDelayOthers(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManager(nil, newTestLogger())
	m.SetDeliveryOutbox(db)
	m.channels = map[string]*core.AlertChannel{
		"down": {ID: "down", Name: "down", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"},
		"up":   {ID: "up", Name: "up", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"},
	}
	dispatcher := &hangingDispatcher{delivered: make(chan string, 8), release: make(chan struct{})}
	m.dispatchers[core.ChannelWebHook] = dispatcher
	rule := &core.AlertRule{ID: "r", Name: "r", Channels: []string{"down", "up"}}
	enqueue := func(soul string) {
		m.enqueueAlert(rule, &core.AlertEvent{ID: "e-" + soul, RuleID: "r", SoulID: soul, WorkspaceID: "default", Status: core.SoulDead, Timestamp: time.Now()})
	}
	enqueue("s1")
	enqueue("s2")
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(dispatcher.release)
		if err := m.Stop(); err != nil {
			t.Error(err)
		}
	}()
	m.EnableDeliveryOutbox()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-dispatcher.delivered:
			if got != want {
				t.Fatalf("delivered %s, want %s", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits behind the channel that does not answer", want)
		}
	}
	expect("s1")
	expect("s2")
	enqueue("s3") // while the other channel is still hanging
	expect("s3")
}
