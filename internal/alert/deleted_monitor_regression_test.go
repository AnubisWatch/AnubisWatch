package alert

import (
	"errors"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func openIncident(m *Manager, id, soul string) {
	m.mu.Lock()
	m.incidents[id] = &core.Incident{ID: id, RuleID: "r", SoulID: soul, WorkspaceID: "default", Status: core.IncidentOpen}
	m.mu.Unlock()
}

func (m *Manager) statusOf(id string) (core.IncidentStatus, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.incidents[id].Status, m.incidents[id].ResolvedBy
}

// A deleted monitor left its incidents open for good: no check could resolve
// them.
func TestIncidentsOfDeletedMonitorsAreClosed(t *testing.T) {
	lookup := func(_, id string) (bool, error) {
		if id == "unknown" {
			return false, errors.New("storage closed")
		}
		return id == "kept", nil
	}
	for _, owns := range []bool{true, false} {
		m := NewManager(&mockAlertStorage{}, newTestLogger())
		m.SetDeliveryRetries(&sharedDeliveries{items: map[string][]byte{}}, func(string) bool { return owns })
		m.closeDeletedMonitors() // without a lookup nothing is known to be gone
		m.SetMonitorLookup(lookup)
		for _, soul := range []string{"kept", "gone", "unknown", ""} {
			openIncident(m, "i-"+soul, soul)
		}
		m.closeDeletedMonitors()
		for _, soul := range []string{"kept", "unknown", ""} {
			if status, _ := m.statusOf("i-" + soul); status != core.IncidentOpen {
				t.Errorf("owner=%v: incident of monitor %q is %s, want open", owns, soul, status)
			}
		}
		status, by := m.statusOf("i-gone")
		if closed := status == core.IncidentResolved && by == ResolvedMonitorDeleted; closed != owns {
			t.Errorf("owner=%v: incident of the deleted monitor is %s by %q", owns, status, by)
		}
		// The node that took the deletion does not wait for the owner.
		m.MonitorDeleted("kept")
		m.MonitorDeleted("gone")
		if status, _ := m.statusOf("i-gone"); status != core.IncidentResolved {
			t.Errorf("owner=%v: still %s after the deletion", owns, status)
		}
		if status, _ := m.statusOf("i-kept"); status != core.IncidentOpen {
			t.Errorf("a monitor that exists lost its incident")
		}
	}
}

// Nothing is sent any more about a monitor that was deleted meanwhile.
func TestWaitingNotificationsOfADeletedMonitorAreDropped(t *testing.T) {
	r := newReceiver()
	r.set("a", true)
	n := newRetryNode(t, &sharedDeliveries{items: map[string][]byte{}}, r, afterOneFailure, true, "a")
	n.monitorExists = func(_, id string) (bool, error) { return id == "kept", nil }
	n.check("kept", up, down)
	n.check("gone", up, down)
	r.set("a", false)
	n.retry()
	wantReceived(t, r, "a", "kept dead")
	if left := n.ChannelDeliveries("default"); len(left) != 0 {
		t.Fatalf("still pending: %v", left)
	}
}
