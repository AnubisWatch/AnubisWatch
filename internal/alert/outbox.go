package alert

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// maxPendingAge is how long a notification is worth delivering. After a long
// outage of a channel, alerts from days ago would only bury the current ones.
const maxPendingAge = 24 * time.Hour

// DeliveryOutbox stores pending per-channel notifications on a standalone node.
type DeliveryOutbox interface {
	ListWorkspaceIDs() []string
	SavePendingAlertDeliveries([]*core.PendingAlertDelivery) error
	SavePendingAlertDelivery(*core.PendingAlertDelivery) error
	SaveIncidentAndPendingAlertDeliveries(*core.Incident, []*core.PendingAlertDelivery) error
	ListPendingAlertDeliveries(string) ([]core.PendingAlertDelivery, error)
	DeletePendingAlertDelivery(string, string, string) error
}

// SetDeliveryOutbox must be called before Start and before accepting judgments.
func (m *Manager) SetDeliveryOutbox(store DeliveryOutbox) {
	m.outbox = store
	m.outboxReady = make(chan struct{})
}

// EnableDeliveryOutbox starts replay after configured channels are loaded.
func (m *Manager) EnableDeliveryOutbox() {
	if m.outboxReady != nil {
		m.outboxReadyOnce.Do(func() { close(m.outboxReady) })
	}
}

func channelFingerprint(ch *core.AlertChannel) (string, error) {
	config := *ch
	config.CreatedAt, config.UpdatedAt = time.Time{}, time.Time{}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

// persistDelivery snapshots eligible channel identities before acknowledging
// admission. Changed channels are fenced at delivery to prevent old messages
// from being sent to a newly configured destination.
func (m *Manager) persistDelivery(rule *core.AlertRule, event *core.AlertEvent) error {
	records, err := m.prepareDeliveries(rule, event)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		m.logger.Warn("Alert has no eligible channel", "rule", rule.ID, "soul_id", event.SoulID)
		m.notifyAlert(event)
		return nil
	}
	if err := m.outbox.SavePendingAlertDeliveries(records); err != nil {
		return err
	}
	m.notifyAlert(event)
	m.wakeOutbox()
	return nil
}

func (m *Manager) prepareDeliveries(rule *core.AlertRule, event *core.AlertEvent) ([]*core.PendingAlertDelivery, error) {
	eventCopy := *event
	eventCopy.WorkspaceID = defaultWorkspace(event.WorkspaceID)
	m.mu.RLock()
	seen := make(map[string]bool)
	var records []*core.PendingAlertDelivery
	var filtered uint64
	for _, id := range slices.Concat(rule.Channels, event.AlsoNotify) {
		if seen[id] {
			continue
		}
		seen[id] = true
		ch := m.channels[id]
		if ch == nil || defaultWorkspace(ch.WorkspaceID) != eventCopy.WorkspaceID {
			continue
		}
		channelEvent := eventCopy
		channelEvent.ChannelID, channelEvent.ChannelType = ch.ID, ch.Type
		if !wantsEvent(ch, &channelEvent) {
			filtered++
			continue
		}
		fingerprint, err := channelFingerprint(ch)
		if err != nil {
			m.mu.RUnlock()
			return nil, fmt.Errorf("fingerprint channel: %w", err)
		}
		record := &core.PendingAlertDelivery{Event: eventCopy, ChannelID: ch.ID, ChannelFingerprint: fingerprint}
		m.stampFailure(record)
		records = append(records, record)
	}
	m.mu.RUnlock()
	if filtered > 0 {
		m.mu.Lock()
		m.stats.filteredAlerts += filtered
		m.mu.Unlock()
	}
	return records, nil
}

func (m *Manager) wakeOutbox() {
	select {
	case m.outboxWake <- struct{}{}:
	default:
	}
}

func (m *Manager) lockStandaloneIncidentWrite() func() {
	if m.outbox == nil {
		return func() {}
	}
	m.incidentWriteMu.Lock()
	return m.incidentWriteMu.Unlock
}

// recordIncidentWithOutbox commits a rule-triggered incident and its eligible
// notification records together. A deduplicated check updates the incident
// history only if it says something new, and creates no other delivery.
func (m *Manager) recordIncidentWithOutbox(rule *core.AlertRule, soul *core.Soul, event *core.AlertEvent, statusGeneration uint64) {
	m.dedupMu.Lock()
	duplicate := m.isDuplicate(rule, event)
	var records []*core.PendingAlertDelivery
	var err error
	if !duplicate {
		records, err = m.prepareDeliveries(rule, event)
		if err != nil {
			m.releaseDedupLocked(event)
			m.rememberFailedTransition(rule, soul, event, statusGeneration)
			m.dedupMu.Unlock()
			m.outboxPersistFailed.Add(1)
			m.logger.Error("Failed to prepare alert notification", "soul_id", soul.ID, "error", err)
			return
		}
	}
	m.incidentWriteMu.Lock()
	m.mu.Lock()
	workspace := defaultWorkspace(soul.WorkspaceID)
	var target *core.Incident
	for _, incident := range m.incidents {
		if incident.RuleID == rule.ID && incident.SoulID == soul.ID && workspaceOrDefault(incident.WorkspaceID) == workspace && incident.Status != core.IncidentResolved {
			target = incident
			break
		}
	}
	created := target == nil
	var updated core.Incident
	if created {
		updated = core.Incident{ID: generateIncidentID(), RuleID: rule.ID, SoulID: soul.ID, SoulName: soul.Name, SoulType: soul.Type,
			WorkspaceID: workspace, Status: core.IncidentOpen, Severity: event.Severity, StartedAt: event.Timestamp,
			Events: []core.AlertEvent{*event}}
	} else {
		updated = *target
		updated.WorkspaceID = workspace
		updated.Events = appendIncidentEvent(target.Events, *event)
	}
	// A repeat that notifies nobody changes nothing worth storing.
	repeat := !created && len(records) == 0 && workspaceOrDefault(target.WorkspaceID) == target.WorkspaceID && repeatsLastEvent(target.Events, event)
	if repeat {
		updated = *target
	} else if err := m.outbox.SaveIncidentAndPendingAlertDeliveries(&updated, records); err != nil {
		m.mu.Unlock()
		m.incidentWriteMu.Unlock()
		if !duplicate {
			m.releaseDedupLocked(event)
			m.rememberFailedTransition(rule, soul, event, statusGeneration)
		}
		m.dedupMu.Unlock()
		m.outboxPersistFailed.Add(1)
		m.logger.Error("Failed to persist alert incident", "soul_id", soul.ID, "error", err)
		return
	}
	if created {
		target = &updated
		m.incidents[updated.ID] = target
	} else {
		*target = updated
	}
	m.clearCommittedTransitionLocked(rule, soul, event)
	var notify func()
	if created {
		notify = m.incidentNotifier(target)
	}
	m.mu.Unlock()
	m.incidentWriteMu.Unlock()
	if !duplicate {
		m.persistDedup(event)
	}
	m.dedupMu.Unlock()
	if notify != nil {
		notify()
	}
	if !duplicate {
		if len(records) == 0 {
			m.logger.Warn("Alert has no eligible channel", "rule", rule.ID, "soul_id", soul.ID)
		}
		m.notifyAlert(event)
		if len(records) > 0 {
			m.wakeOutbox()
		}
	}
}

// resolveWithOutbox commits the resolved incident and its recovery deliveries
// together. On failure the incident remains open and a later healthy judgment
// can retry without relying on a volatile notification queue.
func (m *Manager) resolveWithOutbox(rule *core.AlertRule, soul *core.Soul, previous core.SoulStatus, judgment *core.Judgment) {
	m.mu.RLock()
	hasOpenIncident := false
	var escalated []string
	var severity core.Severity
	for _, incident := range m.incidents {
		if incident.RuleID == rule.ID && incident.SoulID == soul.ID && workspaceOrDefault(incident.WorkspaceID) == defaultWorkspace(soul.WorkspaceID) && incident.Status != core.IncidentResolved {
			hasOpenIncident = true
			escalated = escalatedChannels(rule, incident)
			severity = incident.Severity
			break
		}
	}
	m.mu.RUnlock()
	if !hasOpenIncident {
		return
	}
	event := &core.AlertEvent{
		ID: generateAlertID(), RuleID: rule.ID, SoulID: soul.ID,
		SoulName: soul.Name, SoulType: soul.Type, WorkspaceID: defaultWorkspace(soul.WorkspaceID),
		Status: core.SoulAlive, PrevStatus: previous, Judgment: judgment,
		Message: judgment.Message, Details: m.extractDetails(judgment),
		Severity: core.SeverityInfo, Timestamp: time.Now().UTC(), AlsoNotify: escalated, Recovered: severity,
	}
	records, err := m.prepareDeliveries(rule, event)
	if err != nil {
		m.outboxPersistFailed.Add(1)
		m.logger.Error("Failed to prepare recovery notification", "soul_id", soul.ID, "error", err)
		return
	}
	m.incidentWriteMu.Lock()
	m.mu.Lock()
	var target *core.Incident
	for _, incident := range m.incidents {
		if incident.RuleID == rule.ID && incident.SoulID == soul.ID && workspaceOrDefault(incident.WorkspaceID) == defaultWorkspace(soul.WorkspaceID) && incident.Status != core.IncidentResolved {
			target = incident
			break
		}
	}
	if target == nil {
		m.mu.Unlock()
		m.incidentWriteMu.Unlock()
		return
	}
	updated := *target
	updated.WorkspaceID = defaultWorkspace(updated.WorkspaceID)
	now := time.Now().UTC()
	updated.Status = core.IncidentResolved
	updated.ResolvedAt = &now
	updated.ResolvedBy = "auto-resolved"
	if err := m.outbox.SaveIncidentAndPendingAlertDeliveries(&updated, records); err != nil {
		m.mu.Unlock()
		m.incidentWriteMu.Unlock()
		m.outboxPersistFailed.Add(1)
		m.logger.Error("Failed to persist incident recovery", "incident_id", updated.ID, "error", err)
		return
	}
	*target = updated
	m.stats.resolvedAlerts++
	notify := m.incidentNotifier(target)
	m.mu.Unlock()
	m.incidentWriteMu.Unlock()
	notify()
	if len(records) == 0 {
		m.logger.Warn("Recovery has no eligible channel", "rule", rule.ID, "soul_id", soul.ID)
	}
	m.forgetFailures(rule.ID, soul)
	m.notifyAlert(event)
	if len(records) > 0 {
		m.wakeOutbox()
	}
}

func (m *Manager) enqueueRecovery(rule *core.AlertRule, event *core.AlertEvent) {
	if m.outbox != nil {
		if err := m.persistDelivery(rule, event); err != nil {
			m.outboxPersistFailed.Add(1)
			m.logger.Error("Failed to persist recovery notification", "soul_id", event.SoulID, "error", err)
		}
		return
	}
	select {
	case m.queue <- event:
	default:
		m.queueDropped.Add(1)
		m.logger.Warn("Alert queue full, dropping recovery event", "soul_id", event.SoulID)
	}
}

func (m *Manager) runOutbox() {
	select {
	case <-m.stopCh:
		return
	case <-m.outboxReady:
	}
	defer m.outboxSends.Wait()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
		case <-m.outboxWake:
		}
		m.startOutboxDeliveries()
	}
}

type outboxChannel struct{ workspace, channel string }

// startOutboxDeliveries sends the due records, each channel on its own: a
// destination that does not answer takes the whole delivery timeout for every
// record, which must not hold up the channels that work. One goroutine per
// channel keeps the order for each soul and never sends a record twice at once.
// Only one caller may run it at a time.
func (m *Manager) startOutboxDeliveries() {
	m.flushKept()
	// Channels still sending are skipped. This is decided before the records
	// are read: a list read while a channel is sending may hold records that
	// it completes before the list is used.
	m.outboxMu.Lock()
	busy := make(map[outboxChannel]bool, len(m.outboxBusy))
	for key := range m.outboxBusy {
		busy[key] = true
	}
	m.outboxMu.Unlock()

	store := m.pendingStore()
	var pending int64
	scanFailed := false
	due := make(map[outboxChannel][]core.PendingAlertDelivery)
	for _, ws := range store.ListWorkspaceIDs() {
		items, err := store.ListPendingAlertDeliveries(ws)
		if err != nil {
			m.logger.Error("Failed to load notification outbox", "workspace", ws, "error", err)
			scanFailed = true
			continue
		}
		pending += int64(len(items))
		sort.Slice(items, func(i, j int) bool {
			if items[i].Event.Timestamp.Equal(items[j].Event.Timestamp) {
				return items[i].Event.ID < items[j].Event.ID
			}
			return items[i].Event.Timestamp.Before(items[j].Event.Timestamp)
		})
		for _, item := range items {
			if m.retries != nil && !m.retries.owns(item.Event.SoulID) {
				// Another node sends it. A record nobody took care of in time
				// is removed by any node.
				if ts := item.Event.Timestamp; !ts.IsZero() && time.Since(ts) > maxPendingAge+time.Hour {
					m.dropPending(&item, "older than 24 hours")
				}
				continue
			}
			if key := (outboxChannel{ws, item.ChannelID}); !busy[key] {
				due[key] = append(due[key], item)
			}
		}
	}
	if !scanFailed {
		m.outboxPending.Store(pending)
	}
	for key, items := range due {
		m.outboxMu.Lock()
		if m.outboxBusy == nil {
			m.outboxBusy = make(map[outboxChannel]bool)
		}
		m.outboxBusy[key] = true
		m.outboxMu.Unlock()
		m.outboxSends.Add(1)
		go func() {
			defer m.outboxSends.Done()
			m.deliverChannel(items)
			m.outboxMu.Lock()
			delete(m.outboxBusy, key)
			m.outboxMu.Unlock()
		}()
	}
}

// deliverChannel sends one channel's records in order. A soul whose older
// record is waiting for its retry keeps its newer ones back; the channel's
// other souls go on until a send fails, which ends this round.
func (m *Manager) deliverChannel(items []core.PendingAlertDelivery) {
	blocked := make(map[string]bool)
	repeated := repeatedByNewer(items)
	for i := range items {
		select {
		case <-m.stopCh:
			return
		default:
		}
		item := &items[i]
		if reason := m.undeliverable(item); reason != "" {
			if m.dropPending(item, reason) {
				m.outboxPending.Add(-1)
			}
			continue
		}
		if repeated[i] {
			if m.dropPending(item, "repeated by a newer notification") {
				m.outboxPending.Add(-1)
			}
			continue
		}
		// A record for the channel's earlier configuration is not sent unless
		// that configuration comes back, so newer alerts do not wait for it.
		if m.channelChanged(item) {
			// In a cluster the next failing check announces it through the
			// new configuration instead.
			if m.retries != nil && m.pendingChannel(item) != nil && m.dropPending(item, "channel configuration changed") {
				m.outboxPending.Add(-1)
				m.releaseUndelivered(&item.Event)
			}
			continue
		}
		if blocked[item.Event.SoulID] {
			continue
		}
		if time.Now().Before(item.NextAttempt) {
			blocked[item.Event.SoulID] = true
			continue
		}
		if m.channelWaits(item) {
			blocked[item.Event.SoulID] = true
			continue
		}
		switch m.deliverPending(item) {
		case deliveryDone:
			m.outboxPending.Add(-1)
		case deliveryDeferred:
			blocked[item.Event.SoulID] = true
		case deliveryFailed:
			return
		}
	}
}

// repeatedByNewer finds the reminders that piled up behind a send that did not
// succeed. While a soul stays down its rule repeats the alert after every
// cooldown; a channel that comes back needs the latest one, not all of them.
// Only neighbours with the same status count, so down, up, down stays three.
func repeatedByNewer(items []core.PendingAlertDelivery) []bool {
	type source struct{ rule, soul string }
	repeated := make([]bool, len(items))
	last := make(map[source]int)
	stuck := make(map[source]bool)
	for i := range items {
		event := &items[i].Event
		key := source{event.RuleID, event.SoulID}
		j, seen := last[key]
		same := seen && event.RuleID != "" &&
			dedupStatus(&items[j].Event) == dedupStatus(event) &&
			items[j].ChannelFingerprint == items[i].ChannelFingerprint
		// The first of a row was tried without success, or not even tried
		// because its channel was down; those after it only waited for it.
		stuck[key] = same && (stuck[key] || items[j].Attempts > 0 || !items[j].FailingSince.IsZero())
		if stuck[key] {
			repeated[j] = true
		}
		last[key] = i
	}
	return repeated
}

// undeliverable says why a record can never be delivered, or returns "".
func (m *Manager) undeliverable(item *core.PendingAlertDelivery) string {
	if ts := item.Event.Timestamp; !ts.IsZero() && time.Since(ts) > maxPendingAge {
		return "older than 24 hours"
	}
	if m.monitorGone(item.Event.WorkspaceID, item.Event.SoulID) {
		return "monitor deleted"
	}
	if reason := m.escalationSettled(item); reason != "" {
		return reason
	}
	// A channel that is only missing from memory (it could not be loaded) is
	// not a deleted one: storage has to confirm it.
	if m.pendingChannel(item) == nil && m.storage != nil {
		_, err := m.storage.GetChannel(item.ChannelID, item.Event.WorkspaceID)
		var missing *core.NotFoundError
		if errors.As(err, &missing) {
			return "channel deleted"
		}
	}
	return ""
}

func (m *Manager) pendingChannel(item *core.PendingAlertDelivery) *core.AlertChannel {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ch := m.channels[item.ChannelID]
	if ch == nil || defaultWorkspace(ch.WorkspaceID) != defaultWorkspace(item.Event.WorkspaceID) {
		return nil
	}
	return ch
}

func (m *Manager) channelChanged(item *core.PendingAlertDelivery) bool {
	ch := m.pendingChannel(item)
	if ch == nil {
		return true
	}
	fingerprint, err := channelFingerprint(ch)
	return err != nil || fingerprint != item.ChannelFingerprint
}

func (m *Manager) dropPending(item *core.PendingAlertDelivery, reason string) bool {
	if err := m.pendingStore().DeletePendingAlertDelivery(item.Event.WorkspaceID, item.Event.ID, item.ChannelID); err != nil {
		m.logger.Error("Failed to drop notification", "channel", item.ChannelID, "error", err)
		return false
	}
	m.logger.Warn("Notification dropped", "channel", item.ChannelID, "soul_id", item.Event.SoulID,
		"event_id", item.Event.ID, "created", item.Event.Timestamp, "attempts", item.Attempts, "reason", reason)
	return true
}

type deliveryResult int

const (
	deliveryDone     deliveryResult = iota
	deliveryDeferred                // this record waits
	deliveryFailed                  // the destination did not accept it
)

func (m *Manager) deliverPending(item *core.PendingAlertDelivery) deliveryResult {
	m.mu.RLock()
	ch := m.channels[item.ChannelID]
	m.mu.RUnlock()
	if ch == nil || defaultWorkspace(ch.WorkspaceID) != item.Event.WorkspaceID {
		m.deferPending(item, "channel unavailable")
		return deliveryDeferred
	}
	fingerprint, err := channelFingerprint(ch)
	if err != nil || fingerprint != item.ChannelFingerprint {
		m.deferPending(item, "channel configuration changed")
		return deliveryDeferred
	}
	// A clustered notification passed the rate limit before its first send.
	// An escalation is never limited.
	limited := m.retries == nil && item.IncidentID == ""
	if limited && m.isRateLimited(ch, &item.Event) {
		m.mu.Lock()
		m.stats.rateLimitedAlerts++
		m.mu.Unlock()
		m.deferPending(item, "channel rate limited")
		return deliveryDeferred
	}
	event := item.Event
	event.ChannelID, event.ChannelType = ch.ID, ch.Type
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err = m.sendToChannel(ctx, &event, ch)
	cancel()
	m.noteChannelResult(ch, err)
	if err != nil {
		if limited {
			m.refundRateLimit(ch, &item.Event)
		}
		m.stampFailure(item)
		m.deferPending(item, "delivery failed: "+deliveryFailureReason(err))
		return deliveryFailed
	}
	if err := m.pendingStore().DeletePendingAlertDelivery(item.Event.WorkspaceID, item.Event.ID, item.ChannelID); err != nil {
		m.logger.Error("Failed to complete notification", "channel", item.ChannelID, "error", err)
		return deliveryDeferred
	}
	return deliveryDone
}

// refundRateLimit gives back the send a channel did not accept: the limit
// protects the receiver, who never saw it, and the retry must not wait for the
// next window.
func (m *Manager) refundRateLimit(ch *core.AlertChannel, event *core.AlertEvent) {
	if !ch.RateLimit.Enabled {
		return
	}
	m.history.Mu.Lock()
	entry := m.history.Entries[rateLimitKey(ch.ID, event.SoulID, ch.RateLimit.GroupingKey)]
	if entry == nil || entry.Count == 0 {
		m.history.Mu.Unlock()
		return
	}
	entry.Count--
	snapshot := *entry
	m.history.Mu.Unlock()
	m.persistHistoryEntry(event.WorkspaceID, snapshot)
}

func (m *Manager) deferPending(item *core.PendingAlertDelivery, reason string) {
	if item.Attempts < 1_000_000 {
		item.Attempts++
	}
	delay := retryDelay(item.Attempts)
	item.NextAttempt = time.Now().UTC().Add(delay)
	if err := m.pendingStore().SavePendingAlertDelivery(item); err != nil {
		m.logger.Error("Failed to persist notification retry", "channel", item.ChannelID, "error", err)
	}
	m.logger.Warn("Notification remains pending", "channel", item.ChannelID, "reason", reason, "retry_after", delay)
}
