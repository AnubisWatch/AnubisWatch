package alert

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// escalateIncident takes an incident to its next stage: the stage's channels
// get a notification that is stored before the stage counts as reached and
// then delivered, and retried, like any other.
func (m *Manager) escalateIncident(incident *core.Incident, rule *core.AlertRule) {
	release := m.lockStandaloneIncidentWrite()
	defer release()

	m.mu.Lock()
	// An acknowledgement or a replicated record may have replaced the incident
	// since it was found due.
	target := incident
	if current := m.incidents[incident.ID]; current != nil {
		target = current
	}
	esc := rule.Escalation
	if esc == nil || target.EscalationLevel >= len(esc.Stages) || target.Status == core.IncidentResolved {
		m.mu.Unlock()
		return
	}
	level := target.EscalationLevel
	stage := esc.Stages[level]
	untilResolved := stage.Condition == "not_resolved"
	if target.AckedAt != nil && !untilResolved {
		m.mu.Unlock()
		return
	}

	workspace := workspaceOrDefault(target.WorkspaceID)
	now := time.Now()
	event := core.AlertEvent{
		ID:          generateAlertID(),
		SoulID:      target.SoulID,
		SoulName:    target.SoulName,
		SoulType:    target.SoulType,
		WorkspaceID: workspace,
		Status:      core.SoulDead,
		PrevStatus:  core.SoulDead,
		Message:     fmt.Sprintf("[ESCALATED Level %d] %s", level+1, target.SoulName),
		Severity:    core.SeverityCritical,
		Timestamp:   now,
	}
	// A slow or degraded monitor is not down.
	if n := len(target.Events); n > 0 {
		last := target.Events[n-1]
		event.Status, event.PrevStatus, event.Breach = last.Status, last.Status, last.Status == core.SoulAlive
	}
	var channels []*core.AlertChannel
	var records []*core.PendingAlertDelivery
	for i, id := range stage.Channels {
		// Same eligibility as dispatch: a disabled channel is never notified
		// and a channel of another workspace never sees this incident.
		ch := m.channels[id]
		if ch == nil || !ch.Enabled || workspaceOrDefault(ch.WorkspaceID) != workspace || slices.Contains(stage.Channels[:i], id) {
			continue
		}
		fingerprint, err := channelFingerprint(ch)
		if err != nil {
			m.logger.Error("Failed to prepare escalation", "channel", id, "incident_id", target.ID, "error", err)
			continue
		}
		record := &core.PendingAlertDelivery{Event: event, ChannelID: id, ChannelFingerprint: fingerprint,
			IncidentID: target.ID, UntilResolved: untilResolved}
		m.stampFailure(record)
		channels, records = append(channels, ch), append(records, record)
	}
	if len(channels) == 0 {
		m.logger.Warn("No escalation channels available", "incident_id", target.ID, "rule_id", rule.ID, "level", level+1)
		if level+1 == len(esc.Stages) {
			m.mu.Unlock()
			return
		}
		// The stages after this one may still reach someone.
	}

	updated := *target
	updated.EscalationLevel = level + 1
	updated.LastEscalatedAt = &now
	if m.outbox != nil {
		updated.WorkspaceID = workspace
		if err := m.outbox.SaveIncidentAndPendingAlertDeliveries(&updated, records); err != nil {
			m.mu.Unlock()
			m.outboxPersistFailed.Add(1)
			m.logger.Error("Failed to save escalated incident; it will be tried again", "incident_id", updated.ID, "error", err)
			return
		}
	}
	*target = updated
	notify := m.incidentNotifier(target)
	m.mu.Unlock()

	switch {
	case m.outbox != nil:
		m.wakeOutbox()
	case m.retries != nil:
		// Kept first: a node that stops in between repeats a stage rather
		// than losing it.
		for _, record := range records {
			m.keepForRetry(record)
		}
		m.saveEscalation(&updated)
	default:
		for _, ch := range channels {
			attempt := event
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := m.sendToChannel(ctx, &attempt, ch); err != nil {
				m.logger.Error("Failed to send escalation alert", "channel", ch.ID, "incident_id", updated.ID, "error", err)
			}
			cancel()
		}
		m.saveEscalation(&updated)
	}
	notify()
	m.logger.Info("Incident escalated", "incident_id", updated.ID, "level", updated.EscalationLevel, "channels", len(channels))
}

// escalatedChannels returns the channels of the stages an incident has reached.
func escalatedChannels(rule *core.AlertRule, incident *core.Incident) []string {
	if rule.Escalation == nil {
		return nil
	}
	stages := rule.Escalation.Stages
	var ids []string
	for _, stage := range stages[:min(max(incident.EscalationLevel, 0), len(stages))] {
		ids = append(ids, stage.Channels...)
	}
	return ids
}

// wantsEvent applies a channel's filters. An escalation ignores them, so the
// recovery that ends it does too.
func wantsEvent(ch *core.AlertChannel, event *core.AlertEvent) bool {
	return ch.ShouldNotify(event) || (ch.Enabled && slices.Contains(event.AlsoNotify, ch.ID))
}

// saveEscalation stores the stage reached. The write is waited for where the
// storage allows it, so it does not land seconds later on top of an
// acknowledgement; without a quorum it is queued instead.
func (m *Manager) saveEscalation(incident *core.Incident) {
	if m.storage == nil {
		return
	}
	if durable, ok := m.storage.(DurableIncidentStore); ok {
		err := durable.SaveIncidentDurable(incident)
		if err == nil {
			return
		}
		m.logger.Warn("Escalated incident not committed yet", "incident_id", incident.ID, "error", err)
	}
	if err := m.storage.SaveIncident(incident); err != nil {
		m.logger.Error("Failed to save escalated incident", "incident_id", incident.ID, "error", err)
	}
}

// keepEscalation carries the stage current has reached into a version of the
// incident that was written before it. Stages only go forward.
func keepEscalation(incident, current *core.Incident) {
	if current.EscalationLevel > incident.EscalationLevel {
		incident.EscalationLevel = current.EscalationLevel
		incident.LastEscalatedAt = current.LastEscalatedAt
	}
}

// escalationSettled says why a waiting escalation is no longer needed, or
// returns "".
func (m *Manager) escalationSettled(item *core.PendingAlertDelivery) string {
	if item.IncidentID == "" {
		return ""
	}
	m.mu.RLock()
	incident := m.incidents[item.IncidentID]
	var status core.IncidentStatus
	acked := false
	if incident != nil {
		status, acked = incident.Status, incident.AckedAt != nil
	}
	m.mu.RUnlock()
	if incident == nil && m.storage != nil {
		// Resolved incidents are not loaded at start.
		if stored, err := m.storage.GetIncident(item.IncidentID); err == nil && stored != nil {
			status, acked = stored.Status, stored.AckedAt != nil
		}
	}
	switch {
	case status == core.IncidentResolved:
		return "incident resolved"
	case acked && !item.UntilResolved:
		return "incident acknowledged"
	}
	return ""
}
