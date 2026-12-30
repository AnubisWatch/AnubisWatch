package alert

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// sharedDeliveries stands in for the replicated keyspace of a cluster.
type sharedDeliveries struct {
	mu    sync.Mutex
	items map[string][]byte
	err   error
}

func (s *sharedDeliveries) SavePendingDelivery(item *core.PendingAlertDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	data, err := json.Marshal(item)
	s.items[item.Event.ID+"/"+item.ChannelID] = data
	return err
}

func (s *sharedDeliveries) CommitPendingDeliveries(_ string, _ *core.AlertHistoryEntry, items []*core.PendingAlertDelivery) error {
	for _, item := range items {
		if err := s.SavePendingDelivery(item); err != nil {
			return err
		}
	}
	return nil
}

func (s *sharedDeliveries) DeletePendingDelivery(_, eventID, channelID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, eventID+"/"+channelID)
	return s.err
}

func (s *sharedDeliveries) LoadPendingDeliveries() ([]core.PendingAlertDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []core.PendingAlertDelivery
	for _, data := range s.items {
		var item core.PendingAlertDelivery
		if err := json.Unmarshal(data, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *sharedDeliveries) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// receiver is a destination that can be switched off per channel.
type receiver struct {
	mu     sync.Mutex
	down   map[string]bool
	reject string // message never accepted
	tries  map[string]int
	got    map[string][]string
	hold   chan struct{} // when set, a send waits for it
}

func newReceiver() *receiver {
	return &receiver{down: map[string]bool{}, tries: map[string]int{}, got: map[string][]string{}}
}

func (r *receiver) Validate(map[string]any) error { return nil }

func (r *receiver) Send(_ context.Context, event *core.AlertEvent, ch *core.AlertChannel) error {
	r.mu.Lock()
	r.tries[ch.ID]++
	hold := r.hold
	r.mu.Unlock()
	if hold != nil {
		<-hold
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.down[ch.ID] || (r.reject != "" && event.SoulID == r.reject) {
		return fmt.Errorf("dial: %w", syscall.ECONNREFUSED)
	}
	r.got[ch.ID] = append(r.got[ch.ID], event.SoulID+" "+string(event.Status))
	return nil
}

func (r *receiver) set(channel string, down bool) {
	r.mu.Lock()
	r.down[channel] = down
	r.mu.Unlock()
}

func (r *receiver) received(channel string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got[channel])
}

func (r *receiver) attempts(channel string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tries[channel]
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

type retryNode struct {
	*Manager
	t *testing.T
}

func newRetryNode(t *testing.T, shared *sharedDeliveries, to *receiver, cond core.AlertCondition, owns bool, channels ...string) *retryNode {
	t.Helper()
	st := &mockAlertStorage{channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{"r": {
		ID: "r", Enabled: true, AutoResolve: true, Scope: core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{cond}, Channels: channels, Cooldown: core.Duration{Duration: time.Hour},
	}}}
	for _, id := range channels {
		st.channels[id] = &core.AlertChannel{ID: id, Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
	}
	m := NewManager(st, newTestLogger())
	m.dispatchers[core.ChannelWebHook] = to
	m.SetDeliveryRetries(shared, func(string) bool { return owns })
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	return &retryNode{m, t}
}

// check reports one result and waits until its notification was handled.
func (n *retryNode) check(soul string, previous, status core.SoulStatus) {
	n.t.Helper()
	n.ProcessJudgment(&core.Soul{ID: soul, Name: soul, WorkspaceID: "default"}, previous, &core.Judgment{SoulID: soul, Status: status})
	eventually(n.t, "the queue to drain", func() bool { return len(n.queue) == 0 })
	time.Sleep(20 * time.Millisecond)
}

// retry plays the delivery loop once, as if every wait were over.
func (n *retryNode) retry() {
	n.t.Helper()
	n.endChannelWaits()
	n.retries.mu.Lock()
	for key, item := range n.retries.items {
		item.NextAttempt = time.Time{}
		n.retries.items[key] = item
	}
	n.retries.mu.Unlock()
	n.flushOutbox()
}

var (
	afterOneFailure = core.AlertCondition{Type: "consecutive_failures", Threshold: 1}
	onGoingDown     = core.AlertCondition{Type: "status_change", From: "alive", To: "dead"}
)

const (
	up   = core.SoulAlive
	down = core.SoulDead
)

func wantReceived(t *testing.T, r *receiver, channel string, want ...string) {
	t.Helper()
	if got := r.received(channel); !slices.Equal(got, want) {
		t.Fatalf("channel %s received %v, want %v", channel, got, want)
	}
}

// In a cluster a notification its channel refused was lost, unless the rule
// happened to fire again: recoveries, the second channel of a rule and rules
// on a change of status were never told.
func TestClusterDeliversWhatAChannelMissed(t *testing.T) {
	t.Run("recovery", func(t *testing.T) {
		shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
		n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
		n.check("s", up, down)
		r.set("a", true)
		n.check("s", down, up)
		wantReceived(t, r, "a", "s dead")
		r.set("a", false)
		n.retry()
		wantReceived(t, r, "a", "s dead", "s alive")
		if shared.count() != 0 {
			t.Fatal("a delivered notification is still pending")
		}
	})
	t.Run("one of two channels", func(t *testing.T) {
		shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
		n := newRetryNode(t, shared, r, afterOneFailure, true, "a", "b")
		r.set("b", true)
		n.check("s", up, down)
		r.set("b", false)
		n.retry()
		wantReceived(t, r, "a", "s dead")
		wantReceived(t, r, "b", "s dead")
	})
	t.Run("change of status", func(t *testing.T) {
		shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
		n := newRetryNode(t, shared, r, onGoingDown, true, "a")
		r.set("a", true)
		n.check("s", up, down)
		r.set("a", false)
		n.check("s", down, down)
		n.retry()
		wantReceived(t, r, "a", "s dead")
	})
	t.Run("outage and recovery stay in order", func(t *testing.T) {
		shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
		n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
		r.set("a", true)
		n.check("s", up, down)
		r.set("a", false)
		n.check("s", down, up)
		wantReceived(t, r, "a")
		n.retry()
		wantReceived(t, r, "a", "s dead", "s alive")
	})
}

// A channel that is down was sent to again on every check of every monitor.
func TestClusterLeavesADeadChannelAlone(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	r.set("a", true)
	for i := range 5 {
		soul := fmt.Sprintf("s%d", i)
		n.check(soul, up, down)
		for range 10 {
			n.check(soul, down, down)
		}
	}
	if tries := r.attempts("a"); tries != 1 {
		t.Fatalf("55 checks sent to a dead channel %d times, want 1", tries)
	}
	if shared.count() != 5 {
		t.Fatalf("%d notifications kept, want one per monitor", shared.count())
	}
	r.set("a", false)
	n.retry()
	if got := r.received("a"); len(got) != 5 {
		t.Fatalf("received %v, want one notification per monitor", got)
	}

	// The waits grow up to a minute.
	ch := n.channels["a"]
	var waits []time.Duration
	for range 9 {
		n.endChannelWaits()
		n.noteChannelResult(ch, errors.New("down"))
		n.outboxMu.Lock()
		waits = append(waits, time.Until(n.channelHealth[outboxChannel{"default", "a"}].next).Round(time.Second))
		n.outboxMu.Unlock()
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60, 60}
	for i := range want {
		if waits[i] != want[i]*time.Second {
			t.Fatalf("waits = %v, want %v seconds", waits, want)
		}
	}
}

// The node that takes a monitor over delivers what the previous one could not,
// once; a node that does not own the monitor stays quiet.
func TestClusterRetriesMoveToTheNewOwner(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	r.set("a", true)
	first := newRetryNode(t, shared, r, onGoingDown, true, "a")
	first.check("s", up, down)
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	r.set("a", false)
	bystander := newRetryNode(t, shared, r, onGoingDown, false, "a")
	bystander.retry()
	wantReceived(t, r, "a")
	if state := bystander.ChannelDeliveries("default")["a"]; state.Pending != 1 || state.FailingSince == nil || state.LastError != "connection refused" {
		t.Fatalf("another node shows %+v", state)
	}
	second := newRetryNode(t, shared, r, onGoingDown, true, "a")
	second.retry()
	second.retry()
	wantReceived(t, r, "a", "s dead")

	// Removal reaches the others as a replicated command.
	for _, item := range []string{"s"} {
		bystander.retries.mu.Lock()
		keys := make([]deliveryKey, 0, 1)
		for key := range bystander.retries.items {
			keys = append(keys, key)
		}
		bystander.retries.mu.Unlock()
		if len(keys) != 1 {
			t.Fatalf("records of %s: %v", item, keys)
		}
		bystander.UnloadPendingDelivery(keys[0].workspace, keys[0].event, keys[0].channel)
	}
	if left := bystander.ChannelDeliveries("default"); len(left) != 0 {
		t.Fatalf("still pending elsewhere: %v", left)
	}
}

// One message the destination refuses must not hold back the others.
func TestClusterRefusedMessageDoesNotBlockTheChannel(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	r.reject = "bad"
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	n.check("bad", up, down)
	n.check("good", up, down)
	n.EnableDeliveryOutbox() // the real loop, with the real waits
	eventually(t, "the other monitor's notification", func() bool { return len(r.received("a")) == 1 })
	wantReceived(t, r, "a", "good dead")
}

// A recovery that is ready while the outage is still being sent waits for it.
func TestClusterRecoveryDoesNotOvertakeTheOutage(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	r.hold = make(chan struct{})
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	n.EnableDeliveryOutbox()
	n.check("s", up, down)
	eventually(t, "the first send", func() bool { return r.attempts("a") == 1 })
	n.check("s", down, up)
	time.Sleep(1200 * time.Millisecond) // a turn of the delivery loop
	if tries := r.attempts("a"); tries != 1 {
		t.Fatalf("%d sends while the first one is open", tries)
	}
	close(r.hold)
	eventually(t, "both notifications", func() bool { return len(r.received("a")) == 2 })
	wantReceived(t, r, "a", "s dead", "s alive")
}

// Correcting the address of a broken channel lets the next check tell what
// nobody heard, instead of waiting for the end of the cooldown.
func TestClusterChangedChannelAnnouncesAgain(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	r.set("a", true)
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	n.check("s", up, down)
	r.set("a", false)
	fixed := *n.channels["a"]
	fixed.Config = map[string]any{"url": "https://fixed.example"}
	n.LoadChannel(&fixed)
	n.retry()
	wantReceived(t, r, "a")
	n.check("s", down, down)
	wantReceived(t, r, "a", "s dead")
	if shared.count() != 0 {
		t.Fatal("the notification for the old address is still pending")
	}
}

// A notification that cannot even be kept leaves the next check free to try.
func TestClusterRetryThatCannotBeKeptReleasesTheCooldown(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}, err: errors.New("disk full")}, newReceiver()
	r.set("a", true)
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	n.check("s", up, down)
	shared.mu.Lock()
	shared.err = nil
	shared.mu.Unlock()
	n.check("s", down, down)
	if shared.count() != 1 {
		t.Fatalf("%d kept, want the second check's notification", shared.count())
	}
}

// A snapshot replaces the shared records, but not this node's own ones that
// may not have been applied yet.
func TestResyncReloadsUndeliveredNotifications(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	r.set("a", true)
	n.check("mine", up, down)
	n.LoadPendingDelivery(&core.PendingAlertDelivery{Event: core.AlertEvent{ID: "stale", SoulID: "x", WorkspaceID: "default"}, ChannelID: "a"})
	shared.mu.Lock()
	clear(shared.items)
	shared.mu.Unlock()
	if err := shared.SavePendingDelivery(&core.PendingAlertDelivery{Event: core.AlertEvent{ID: "stored", SoulID: "y", WorkspaceID: "default"}, ChannelID: "a"}); err != nil {
		t.Fatal(err)
	}
	n.Resync()
	items, _ := n.retries.ListPendingAlertDeliveries("default")
	var souls []string
	for _, item := range items {
		souls = append(souls, item.Event.SoulID)
	}
	slices.Sort(souls)
	if !slices.Equal(souls, []string{"mine", "y"}) {
		t.Fatalf("after a snapshot: %v, want mine and y", souls)
	}
}

// On a standalone node the send a channel refused used up its rate limit, so
// the retry waited for the next window.
func TestRefusedSendDoesNotUseUpTheRateLimit(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, r := NewManager(nil, newTestLogger()), newReceiver()
	m.SetDeliveryOutbox(db)
	m.dispatchers[core.ChannelWebHook] = r
	m.channels["a"] = &core.AlertChannel{ID: "a", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default",
		RateLimit: core.RateLimitConfig{Enabled: true, MaxAlerts: 1, Window: core.Duration{Duration: time.Hour}}}
	add := func(id string) {
		t.Helper()
		if err := m.persistDelivery(&core.AlertRule{ID: "r", Channels: []string{"a"}}, &core.AlertEvent{
			ID: id, RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: down, Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	turn := func() {
		t.Helper()
		m.endChannelWaits()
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
	}
	r.set("a", true)
	add("first")
	turn()
	if state := m.ChannelDeliveries("")["a"]; state.Pending != 1 || state.FailingSince == nil || state.LastError != "connection refused" {
		t.Fatalf("a standalone node shows %+v", state)
	}
	r.set("a", false)
	turn()
	wantReceived(t, r, "a", "s dead")
	add("second")
	turn()
	wantReceived(t, r, "a", "s dead") // the limit itself still holds
}

func TestDeliveryFailureReasonNamesNoAddress(t *testing.T) {
	secret, _ := url.Parse("https://hooks.example/T0K3N")
	request := &http.Request{URL: secret}
	cases := []struct {
		err  error
		want string
	}{
		{redactedRequestError(&url.Error{Op: "Post", URL: secret.String(), Err: &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}}, request), "connection refused"},
		{redactedRequestError(&url.Error{Op: "Post", URL: secret.String(), Err: context.DeadlineExceeded}, request), "no answer in time"},
		{&net.DNSError{Name: "hooks.example", Err: "no such host"}, "address not found"},
		{x509.UnknownAuthorityError{}, "certificate not accepted"},
		{errors.New("unexpected status: 404"), "answered with HTTP 404"},
		{errors.New("url SSRF validation failed: 10.0.0.1"), "address not allowed by the security settings"},
		{errors.New("550 mailbox someone@example.com unavailable"), "sending failed"},
	}
	for _, tc := range cases {
		got := deliveryFailureReason(tc.err)
		if got != tc.want {
			t.Errorf("%v: %q, want %q", tc.err, got, tc.want)
		}
		if strings.Contains(got, "example") || strings.Contains(tc.err.Error(), "T0K3N") {
			t.Errorf("%q / %q shows the address", got, tc.err)
		}
	}
}
