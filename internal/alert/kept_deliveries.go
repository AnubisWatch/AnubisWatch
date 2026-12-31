package alert

import (
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// keepRetryInterval is how often kept records are offered to the store again.
const keepRetryInterval = 5 * time.Second

const maxFlushFailures = 3

// keepingOutbox keeps in memory what the store does not take. A notification is
// stored before it is sent, so on a full disk none was sent: the monitoring
// went silent. And one stored earlier could not be removed after its delivery,
// so it was sent again every second.
//
// What is kept is written once the store works again; a restart before that
// loses it.
type keepingOutbox struct {
	DeliveryOutbox
	logger *slog.Logger

	// mu is held during the store's own calls: writing a kept record must not
	// overtake its removal.
	mu        sync.Mutex
	incidents map[string]bool // changed since they were last stored
	pending   map[deliveryKey]*core.PendingAlertDelivery
	done      map[deliveryKey]bool // delivered, still in the store
	nextTry   time.Time
}

// KeepOnWriteFailure returns an outbox that goes on without store while that
// refuses writes.
func KeepOnWriteFailure(store DeliveryOutbox, logger *slog.Logger) DeliveryOutbox {
	return &keepingOutbox{DeliveryOutbox: store, logger: logger, incidents: map[string]bool{},
		pending: map[deliveryKey]*core.PendingAlertDelivery{}, done: map[deliveryKey]bool{}}
}

func keyOf(d *core.PendingAlertDelivery) deliveryKey {
	return deliveryKey{d.Event.WorkspaceID, d.Event.ID, d.ChannelID}
}

func (k *keepingOutbox) emptyLocked() bool {
	return len(k.incidents)+len(k.pending)+len(k.done) == 0
}

func (k *keepingOutbox) noteLocked(err error) {
	if k.emptyLocked() {
		k.logger.Error("Notifications cannot be stored; sending them from memory until they can", "error", err)
		k.nextTry = time.Now().Add(keepRetryInterval)
	}
}

func (k *keepingOutbox) SavePendingAlertDelivery(d *core.PendingAlertDelivery) error {
	return k.SavePendingAlertDeliveries([]*core.PendingAlertDelivery{d})
}

func (k *keepingOutbox) SavePendingAlertDeliveries(records []*core.PendingAlertDelivery) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	err := k.DeliveryOutbox.SavePendingAlertDeliveries(records)
	k.savedLocked(records, err)
	return nil
}

func (k *keepingOutbox) SaveIncidentAndPendingAlertDeliveries(incident *core.Incident, records []*core.PendingAlertDelivery) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	err := k.DeliveryOutbox.SaveIncidentAndPendingAlertDeliveries(incident, records)
	k.savedLocked(records, err)
	if err != nil {
		k.incidents[incident.ID] = true
	} else {
		delete(k.incidents, incident.ID)
	}
	return nil
}

func (k *keepingOutbox) savedLocked(records []*core.PendingAlertDelivery, err error) {
	if err != nil {
		k.noteLocked(err)
	}
	for _, d := range records {
		if err != nil {
			kept := *d
			k.pending[keyOf(d)] = &kept
		} else {
			delete(k.pending, keyOf(d))
		}
	}
}

func (k *keepingOutbox) DeletePendingAlertDelivery(workspace, event, channel string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	key := deliveryKey{workspace, event, channel}
	err := k.DeliveryOutbox.DeletePendingAlertDelivery(workspace, event, channel)
	if err != nil {
		k.noteLocked(err)
		k.done[key] = true
	}
	delete(k.pending, key)
	return nil
}

func (k *keepingOutbox) ListWorkspaceIDs() []string {
	ids := k.DeliveryOutbox.ListWorkspaceIDs()
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.pending {
		if !slices.Contains(ids, key.workspace) {
			ids = append(slices.Clip(ids), key.workspace)
		}
	}
	return ids
}

func (k *keepingOutbox) ListPendingAlertDeliveries(workspace string) ([]core.PendingAlertDelivery, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	stored, err := k.DeliveryOutbox.ListPendingAlertDeliveries(workspace)
	if err != nil || k.emptyLocked() {
		return stored, err
	}
	items := slices.DeleteFunc(stored, func(d core.PendingAlertDelivery) bool {
		key := keyOf(&d)
		return k.done[key] || k.pending[key] != nil
	})
	for key, d := range k.pending {
		if key.workspace == workspace {
			items = append(items, *d)
		}
	}
	return items, nil
}

// flush offers the store what it did not take. current returns an incident as
// it is now, or nil when it is gone; the caller lets nobody else save
// incidents meanwhile.
func (k *keepingOutbox) flush(current func(id string) *core.Incident) {
	k.mu.Lock()
	if k.emptyLocked() || time.Now().Before(k.nextTry) {
		k.mu.Unlock()
		return
	}
	k.nextTry = time.Now().Add(keepRetryInterval)
	ids := slices.Sorted(maps.Keys(k.incidents))
	k.mu.Unlock()
	incidents := make([]*core.Incident, len(ids))
	for i, id := range ids {
		incidents[i] = current(id) // takes the manager's lock, which may wait for ours
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	// A record the store refuses for a reason of its own must not hold up the
	// others; when it refuses everything, a few attempts show that.
	failures := 0
	write := func(err error) (written bool) {
		if err != nil {
			failures++
		}
		return err == nil
	}
	for i, id := range ids {
		if failures < maxFlushFailures && (incidents[i] == nil || write(k.DeliveryOutbox.SaveIncidentAndPendingAlertDeliveries(incidents[i], nil))) {
			delete(k.incidents, id)
		}
	}
	for key := range k.done {
		if failures < maxFlushFailures && write(k.DeliveryOutbox.DeletePendingAlertDelivery(key.workspace, key.event, key.channel)) {
			delete(k.done, key)
		}
	}
	for key, d := range k.pending {
		if failures < maxFlushFailures && write(k.DeliveryOutbox.SavePendingAlertDelivery(d)) {
			delete(k.pending, key)
		}
	}
	if k.emptyLocked() {
		k.logger.Info("Notifications are stored again")
	}
}

// flushKept writes what the outbox had to keep in memory.
func (m *Manager) flushKept() {
	kept, ok := m.outbox.(*keepingOutbox)
	if !ok {
		return
	}
	defer m.lockStandaloneIncidentWrite()()
	kept.flush(func(id string) *core.Incident {
		m.mu.RLock()
		defer m.mu.RUnlock()
		incident := m.incidents[id]
		if incident == nil {
			return nil
		}
		current := listedIncident(incident)
		current.WorkspaceID = defaultWorkspace(current.WorkspaceID)
		return current
	})
}
