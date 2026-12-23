package alert

import "github.com/AnubisWatch/anubiswatch/internal/core"

// The retry is deliberately volatile: if storage cannot commit, the process
// cannot promise recovery after a crash. Keep bounded metadata, not payloads.
const transitionRetryLimit = 10000

type transitionRetryKey struct{ workspace, soul, rule string }
type transitionRetry struct {
	rule              *core.AlertRule
	previous, current core.SoulStatus
	generation        uint64
}

func retryKey(rule *core.AlertRule, soul *core.Soul) transitionRetryKey {
	return transitionRetryKey{defaultWorkspace(soul.WorkspaceID), soul.ID, rule.ID}
}

func (m *Manager) rememberFailedTransition(rule *core.AlertRule, soul *core.Soul, event *core.AlertEvent, generation uint64) {
	if event.PrevStatus == event.Status {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rules[rule.ID] != rule {
		return
	}
	// A newer observation can arrive while the failed write is in flight.
	// Do not resurrect its older transition after the soul has moved on.
	if hold, ok := m.statusSince[soul.ID]; !ok || defaultWorkspace(hold.WorkspaceID) != defaultWorkspace(soul.WorkspaceID) || hold.Status != event.Status || hold.Generation != generation {
		return
	}
	if m.failedTransitions == nil {
		m.failedTransitions = make(map[transitionRetryKey]transitionRetry)
	}
	key := retryKey(rule, soul)
	if _, exists := m.failedTransitions[key]; !exists && len(m.failedTransitions) >= transitionRetryLimit {
		m.transitionRetryDropped.Add(1)
		m.logger.Warn("Failed transition retry capacity reached", "rule", rule.ID, "soul_id", soul.ID)
		return
	}
	m.failedTransitions[key] = transitionRetry{rule: rule, previous: event.PrevStatus, current: event.Status, generation: generation}
}

// transitionRetryPrevious returns the failed transition's original previous
// status only while the rule and current state still match.
func (m *Manager) transitionRetryPrevious(rule *core.AlertRule, soul *core.Soul, previous, current core.SoulStatus) core.SoulStatus {
	if m.outbox == nil {
		return previous
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := retryKey(rule, soul)
	retry, ok := m.failedTransitions[key]
	if !ok || retry.rule != rule || m.rules[rule.ID] != rule {
		return previous
	}
	hold, hasHold := m.statusSince[soul.ID]
	if retry.current != current || !hasHold || defaultWorkspace(hold.WorkspaceID) != defaultWorkspace(soul.WorkspaceID) || hold.Generation != retry.generation {
		delete(m.failedTransitions, key)
		return previous
	}
	return retry.previous
}

func (m *Manager) clearCommittedTransitionLocked(rule *core.AlertRule, soul *core.Soul, event *core.AlertEvent) {
	key := retryKey(rule, soul)
	if retry, ok := m.failedTransitions[key]; ok && retry.rule == rule && retry.previous == event.PrevStatus && retry.current == event.Status {
		delete(m.failedTransitions, key)
	}
}

func (m *Manager) discardTransitionRetry(rule *core.AlertRule, soul *core.Soul) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := retryKey(rule, soul)
	if retry, ok := m.failedTransitions[key]; ok && retry.rule == rule {
		delete(m.failedTransitions, key)
	}
}

// Caller holds mu.
func (m *Manager) clearRuleTransitionRetriesLocked(ruleID string) {
	for key := range m.failedTransitions {
		if key.rule == ruleID {
			delete(m.failedTransitions, key)
		}
	}
}

// Caller holds mu; used for observations suppressed by a maintenance window.
func (m *Manager) discardChangedTransitionRetriesLocked(workspace, soul string, current core.SoulStatus) {
	for key, retry := range m.failedTransitions {
		if key.workspace == workspace && key.soul == soul && retry.current != current {
			delete(m.failedTransitions, key)
		}
	}
}

// ForgetSoulTransitionRetries discards volatile retries when a probe runner is
// unassigned. Committed outbox deliveries are unaffected. Advancing the
// status generation also prevents a write already in flight from restoring a
// retry belonging to the removed runner.
func (m *Manager) ForgetSoulTransitionRetries(workspace, soul string) {
	if m.outbox == nil || soul == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	workspace = defaultWorkspace(workspace)
	for key := range m.failedTransitions {
		if key.workspace == workspace && key.soul == soul {
			delete(m.failedTransitions, key)
		}
	}
	if hold, ok := m.statusSince[soul]; ok && defaultWorkspace(hold.WorkspaceID) == workspace {
		m.statusGeneration++
		hold.Generation = m.statusGeneration
		m.statusSince[soul] = hold
	}
}
