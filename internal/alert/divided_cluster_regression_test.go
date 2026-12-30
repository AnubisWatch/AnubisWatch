package alert

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func (s *sharedDeliveries) fail(err error) {
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

// A node cut off from the cluster still reached the channel and told an outage
// the others announced again after they took the monitor over.
func TestClusterNodeCutOffStaysSilent(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	shared.fail(errors.New("no majority"))
	n.check("s", up, down)
	n.check("s", down, down)
	if tries := r.attempts("a"); tries != 0 {
		t.Fatalf("sent %d notifications the cluster knows nothing of", tries)
	}
	// Nobody else announced it: the next check does.
	shared.fail(nil)
	n.check("s", down, down)
	wantReceived(t, r, "a", "s dead")
	n.check("s", down, down)
	wantReceived(t, r, "a", "s dead")
	n.check("s", down, up)
	wantReceived(t, r, "a", "s dead", "s alive")
}

// The write is confirmed only after another node announced the outage.
func TestClusterLeavesAnAnnouncedAlertAlone(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	rule := n.rules["r"]
	event := &core.AlertEvent{ID: "e1", RuleID: "r", SoulID: "s", Status: down, WorkspaceID: "default", Claimed: true}
	if n.isDuplicate(rule, event) {
		t.Fatal("first alert counts as a duplicate")
	}
	n.LoadDedupState(&core.AlertHistoryEntry{Key: dedupKey("r", "s", down), LastSent: time.Now().Add(time.Second), SoulStatus: down})
	n.dispatch(event)
	if tries := r.attempts("a"); tries != 0 {
		t.Fatalf("sent %d notifications another node had sent", tries)
	}
}

// A rule on a change of status fires once, so its alert has to survive.
func TestClusterKeepsUnconfirmedOneTimeNews(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, onGoingDown, true, "a")
	n.retries.store = &unconfirmed{shared}
	n.check("s", up, down)
	n.retry()
	wantReceived(t, r, "a", "s dead")
}

// unconfirmed takes later writes only, as the batcher does during an outage.
type unconfirmed struct{ *sharedDeliveries }

func (*unconfirmed) CommitPendingDeliveries(string, *core.AlertHistoryEntry, []*core.PendingAlertDelivery) error {
	return errors.New("no majority")
}

type inspectingReceiver struct {
	*receiver
	during func()
}

func (r *inspectingReceiver) Send(ctx context.Context, event *core.AlertEvent, ch *core.AlertChannel) error {
	r.during()
	return r.receiver.Send(ctx, event, ch)
}

// A node that died while sending took the notification with it.
func TestClusterRecordsANotificationBeforeSendingIt(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	held := make(chan []core.PendingAlertDelivery, 1)
	n.dispatchers[core.ChannelWebHook] = &inspectingReceiver{r, func() {
		items, _ := shared.LoadPendingDeliveries()
		held <- items
	}}
	n.check("s", up, down)
	items := <-held
	if len(items) != 1 {
		t.Fatalf("the cluster held %d records during the send, want 1", len(items))
	}
	if time.Until(items[0].NextAttempt) < 30*time.Second {
		t.Fatal("another node may send the record while its first send is under way")
	}
	if shared.count() != 0 {
		t.Fatal("a delivered notification is still pending")
	}
}

// Each side of a divided cluster opened an incident; both ended with their own
// recovery notification, one check apart.
func TestClusterTwoIncidentsOfOneOutageRecoverOnce(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	n.check("s", up, down)
	n.LoadIncident(&core.Incident{ID: "other", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.IncidentOpen, StartedAt: time.Now()})
	n.check("s", down, up)
	n.check("s", up, up)
	wantReceived(t, r, "a", "s dead", "s alive")
	if open := n.ListActiveIncidents(); len(open) != 0 {
		t.Fatalf("%d incidents are still open", len(open))
	}
}

// failingIncidents refuses incident writes while off is set.
type failingIncidents struct {
	*mockAlertStorage
	off bool
}

func (s *failingIncidents) SaveIncident(incident *core.Incident) error {
	if s.off {
		return errors.New("no majority")
	}
	return s.mockAlertStorage.SaveIncident(incident)
}

func TestClusterIncidentWritesThatFail(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	store := &failingIncidents{mockAlertStorage: n.storage.(*mockAlertStorage)}
	n.storage = store

	// Another node's incident replaces the one only this node knows.
	store.off = true
	n.check("s", up, down)
	n.LoadIncident(&core.Incident{ID: "other", RuleID: "r", SoulID: "s", WorkspaceID: "default", Status: core.IncidentOpen, StartedAt: time.Now()})
	if open := n.ListActiveIncidents(); len(open) != 1 || open[0].ID != "other" {
		t.Fatalf("open incidents: %+v", open)
	}

	// An unsaved recovery is not announced; the next healthy check does it.
	n.check("s", down, up)
	wantReceived(t, r, "a", "s dead")
	store.off = false
	n.check("s", up, up)
	wantReceived(t, r, "a", "s dead", "s alive")
}

// An alert waited in the queue while its node was cut off, and went out once
// the node was back, before it learned that another node had announced it.
func TestClusterDropsAnAlertFromBeforeItLostTheMonitor(t *testing.T) {
	shared, r := &sharedDeliveries{items: map[string][]byte{}}, newReceiver()
	n := newRetryNode(t, shared, r, afterOneFailure, true, "a")
	event := &core.AlertEvent{ID: "e1", RuleID: "r", SoulID: "s", Status: down, WorkspaceID: "default", Claimed: true,
		Judgment: &core.Judgment{SoulID: "s", Status: down}, Timestamp: time.Now()}
	n.updateFailureStreak("r", "s", down)
	if n.isDuplicate(n.rules["r"], event) {
		t.Fatal("first alert counts as a duplicate")
	}
	n.SeedOwnedSoul("s", []*core.Judgment{{SoulID: "s", Status: down, Timestamp: time.Now()}})
	n.dispatch(event)
	if tries := r.attempts("a"); tries != 0 {
		t.Fatalf("sent %d alerts from before the monitor moved", tries)
	}
	// Nobody announced it after all: the next check does.
	n.check("s", down, down)
	wantReceived(t, r, "a", "s dead")
}
