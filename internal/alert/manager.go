package alert

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/cenkalti/backoff/v5"
)

// Manager handles alert routing and delivery
// The high priest who receives omens and dispatches messengers
type Manager struct {
	mu               sync.RWMutex
	dedupMu          sync.Mutex        // serializes enqueue claims, persistence and release
	incidentWriteMu  sync.Mutex        // serializes local incident state changes and their writes
	dedupClaims      map[string]string // dedup key -> owning event ID; guarded by history.Mu
	channels         map[string]*core.AlertChannel
	rules            map[string]*core.AlertRule
	history          *core.AlertHistory
	incidents        map[string]*core.Incident
	watchedSince     map[string]time.Time // cluster mode: when this node took a monitor over
	unsavedIncidents map[string]bool      // last save failed; the next event retries it
	// failureStreak tracks consecutive non-alive judgments per (ruleID, soulID).
	// Used by the consecutive_failures condition to know when a streak crosses
	// its threshold. Reset to 0 by any non-failure judgment.
	failureStreak map[string]int
	// Failed transition admissions are kept only in memory until a later
	// judgment can retry them. Protected by mu and bounded by retryLimit.
	failedTransitions map[transitionRetryKey]transitionRetry
	// flapBaselines holds, per flapping soul, the status it had when
	// flapping started (guarded by mu).
	flapBaselines map[string]core.SoulStatus
	// maintenanceBaselines holds, per soul checked during a maintenance
	// window, the status it had before (guarded by mu).
	maintenanceBaselines map[string]core.SoulStatus

	// statusSince records when each soul first entered its current status, so
	// the status_for condition can honour its configured dwell time instead of
	// firing on the first matching judgment. Guarded by mu. Keyed by soulID and
	// holding only the latest status, so a status change resets the clock and
	// the map stays bounded by the number of souls rather than growing per rule.
	statusSince      map[string]statusHold
	statusGeneration uint64
	rateSamples      map[string][]rateSample

	// Dispatchers
	dispatchers map[core.AlertChannelType]ChannelDispatcher

	// State
	running                bool
	stopping               bool
	stopCh                 chan struct{}
	stopDone               chan struct{}
	queue                  chan *core.AlertEvent
	queueDropped           atomic.Uint64
	transitionRetryDropped atomic.Uint64
	outboxPersistFailed    atomic.Uint64
	outboxPending          atomic.Int64
	outbox                 DeliveryOutbox
	outboxWake             chan struct{}
	outboxReady            chan struct{}
	outboxReadyOnce        sync.Once
	outboxMu               sync.Mutex             // guards outboxBusy
	outboxBusy             map[outboxChannel]bool // channels being delivered to
	outboxSends            sync.WaitGroup
	channelHealth          map[outboxChannel]channelHealth // channels whose last send failed; guarded by outboxMu
	retries                *retryQueue                     // cluster mode: undelivered notifications, shared

	// Worker tracking
	wg sync.WaitGroup

	// Statistics counters
	stats struct {
		totalAlerts        uint64
		sentAlerts         uint64
		failedAlerts       uint64
		acknowledgedAlerts uint64
		resolvedAlerts     uint64
		rateLimitedAlerts  uint64
		filteredAlerts     uint64
		lastAlertTime      time.Time
		verdictsBySeverity map[string]uint64
	}

	// Dependencies
	logger  *slog.Logger
	storage AlertStorage
	// monitorExists looks up a monitor or journey; nil: never known to be gone.
	monitorExists func(workspace, id string) (bool, error)

	// monitor returns a monitor, or a journey as the soul its alerts carry;
	// nil when it cannot be found.
	monitor func(workspace, id string) *core.Soul

	// Lifecycle hooks (see SetIncidentHook / SetAlertHook). Guarded by hookMu,
	// not mu, so a hook can call back into the manager without deadlocking.
	hookMu     sync.RWMutex
	onIncident func(*core.Incident)
	onAlert    func(*core.AlertEvent)
}

// SetIncidentHook registers fn to be called after an incident is opened,
// acknowledged, resolved (manually or automatically) or escalated. fn gets a
// snapshot it may keep; it runs outside the manager's locks and must not
// block. The API layer uses it to push live updates without alert importing
// api.
func (m *Manager) SetIncidentHook(fn func(*core.Incident)) {
	m.hookMu.Lock()
	m.onIncident = fn
	m.hookMu.Unlock()
}

// SetAlertHook registers fn to be called once for every alert event the
// worker dispatches to channels. fn gets a copy of the event; it runs on the
// dispatch worker and must not block.
func (m *Manager) SetAlertHook(fn func(*core.AlertEvent)) {
	m.hookMu.Lock()
	m.onAlert = fn
	m.hookMu.Unlock()
}

// incidentNotifier captures a snapshot for the incident hook. Callers must hold mu
// (read or write) so the copy is consistent, and call the returned func after
// releasing it.
func (m *Manager) incidentNotifier(incident *core.Incident) func() {
	m.hookMu.RLock()
	fn := m.onIncident
	m.hookMu.RUnlock()
	if fn == nil || incident == nil {
		return func() {}
	}
	snapshot := *incident
	snapshot.Events = append([]core.AlertEvent(nil), incident.Events...)
	snapshot.Notes = append([]core.IncidentNote(nil), incident.Notes...)
	return func() { fn(&snapshot) }
}

func (m *Manager) notifyAlert(event *core.AlertEvent) {
	m.hookMu.RLock()
	fn := m.onAlert
	m.hookMu.RUnlock()
	if fn == nil || event == nil {
		return
	}
	copied := *event
	fn(&copied)
}

// statusHold records when a soul first entered a given status.
type statusHold struct {
	Status      core.SoulStatus
	Since       time.Time
	Generation  uint64
	WorkspaceID string
}

// ChannelDispatcher sends notifications to a specific channel type
type ChannelDispatcher interface {
	Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error
	Validate(config map[string]any) error
}

// AlertStorage persists alert data
type AlertStorage interface {
	SaveChannel(channel *core.AlertChannel) error
	GetChannel(id string, workspace string) (*core.AlertChannel, error)
	ListChannels(workspace string) ([]*core.AlertChannel, error)
	DeleteChannel(id string, workspace string) error

	SaveRule(rule *core.AlertRule) error
	GetRule(id string, workspace string) (*core.AlertRule, error)
	ListRules(workspace string) ([]*core.AlertRule, error)
	DeleteRule(id string, workspace string) error

	SaveEvent(event *core.AlertEvent) error
	ListEvents(soulID string, limit int) ([]*core.AlertEvent, error)

	SaveIncident(incident *core.Incident) error
	GetIncident(id string) (*core.Incident, error)
	ListActiveIncidents() ([]*core.Incident, error)
}

// IncidentHistoryStorage is implemented by storage that can list resolved
// incidents too. Without it a restarted server knows only the open ones, and
// the incident list and SLA reports lose the rest.
type IncidentHistoryStorage interface {
	ListIncidents() ([]*core.Incident, error)
}

// storedIncidents returns the incidents to hold in memory.
func (m *Manager) storedIncidents() ([]*core.Incident, error) {
	if history, ok := m.storage.(IncidentHistoryStorage); ok {
		return history.ListIncidents()
	}
	return m.storage.ListActiveIncidents()
}

type maintenanceWindowStorage interface {
	ListMaintenanceWindows() ([]*core.MaintenanceWindow, error)
}

// NewManager creates a new alert manager
func NewManager(storage AlertStorage, logger *slog.Logger) *Manager {
	m := &Manager{
		channels:         make(map[string]*core.AlertChannel),
		rules:            make(map[string]*core.AlertRule),
		history:          &core.AlertHistory{Entries: make(map[string]*core.AlertHistoryEntry)},
		incidents:        make(map[string]*core.Incident),
		watchedSince:     make(map[string]time.Time),
		unsavedIncidents: make(map[string]bool),
		failureStreak:    make(map[string]int),
		statusSince:      make(map[string]statusHold),
		dispatchers:      make(map[core.AlertChannelType]ChannelDispatcher),
		stopCh:           make(chan struct{}),
		queue:            make(chan *core.AlertEvent, 1000),
		outboxWake:       make(chan struct{}, 1),
		logger:           logger.With("component", "alert_manager"),
		storage:          storage,
	}
	m.stats.verdictsBySeverity = make(map[string]uint64)

	// Register built-in dispatchers
	m.registerDispatchers()

	return m
}

// Start starts the alert manager
func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running || m.stopping {
		return nil
	}

	m.running = true
	m.stopDone = make(chan struct{})

	// Recreate stopCh if it was closed (allows restart after Stop)
	select {
	case <-m.stopCh:
		m.stopCh = make(chan struct{})
	default:
	}

	// Load channels and rules from storage
	if m.storage != nil {
		channels, err := m.storage.ListChannels("")
		if err != nil {
			m.logger.Warn("Failed to load channels", "error", err)
		} else {
			for _, ch := range channels {
				m.channels[ch.ID] = ch
			}
		}

		rules, err := m.storage.ListRules("")
		if err != nil {
			m.logger.Warn("Failed to load rules", "error", err)
		} else {
			for _, rule := range rules {
				m.rules[rule.ID] = rule
			}
		}

		incidents, err := m.storedIncidents()
		if err != nil {
			m.logger.Warn("Failed to load incidents", "error", err)
		} else {
			for _, incident := range incidents {
				m.incidents[incident.ID] = incident
			}
		}

		m.loadDedupState()
	}
	if m.retries != nil {
		if err := m.retries.reload(); err != nil {
			m.logger.Warn("Failed to load undelivered notifications", "error", err)
		}
	}

	// Start workers
	for i := 0; i < 5; i++ {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.worker()
		}()
	}
	if m.pendingStore() != nil {
		m.wg.Add(1)
		go func() { defer m.wg.Done(); m.runOutbox() }()
	}

	// Start escalation checker
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.escalationChecker()
	}()

	m.logger.Info("Alert manager started",
		"channels", len(m.channels),
		"rules", len(m.rules))

	return nil
}

// Stop stops the alert manager
func (m *Manager) Stop() error {
	m.mu.Lock()
	if m.stopping {
		done := m.stopDone
		m.mu.Unlock()
		<-done
		return nil
	}
	if !m.running {
		m.mu.Unlock()
		return nil
	}

	m.running = false
	m.stopping = true
	stopCh := m.stopCh
	done := m.stopDone
	close(stopCh)
	m.mu.Unlock()

	// Workers may need m.mu while finishing a dispatch, so never wait while
	// holding it. The done channel also makes concurrent Stop calls idempotent.
	m.wg.Wait()

	m.mu.Lock()
	m.stopping = false
	close(done)
	m.mu.Unlock()
	return nil
}

// RegisterChannel adds or updates an alert channel
func (m *Manager) RegisterChannel(channel *core.AlertChannel) error {
	if err := channel.Validate(); err != nil {
		return err
	}
	if err := m.validateChannelConfig(channel); err != nil {
		return err
	}

	m.mu.Lock()
	previous, hadPrevious := m.channels[channel.ID]
	m.channels[channel.ID] = channel
	m.mu.Unlock()

	if m.storage != nil {
		if err := m.storage.SaveChannel(channel); err != nil {
			// In a cluster the save is the replicated write; keeping a channel
			// only this node knows about would make nodes disagree, so undo it
			// and let the caller report the failure.
			// A changed entry is the cluster's: it did take the write.
			m.mu.Lock()
			switch {
			case m.channels[channel.ID] != channel:
			case hadPrevious:
				m.channels[channel.ID] = previous
			default:
				delete(m.channels, channel.ID)
			}
			m.mu.Unlock()
			m.logger.Warn("Failed to save channel", "error", err)
			return fmt.Errorf("save channel: %w", err)
		}
	}

	m.logger.Info("Channel registered",
		"id", channel.ID,
		"name", channel.Name,
		"type", channel.Type)

	return nil
}

// ValidateChannel reports whether RegisterChannel would accept channel, so a
// caller can reject a bad channel before persisting it elsewhere.
func (m *Manager) ValidateChannel(channel *core.AlertChannel) error {
	if err := channel.Validate(); err != nil {
		return err
	}
	return m.validateChannelConfig(channel)
}

func (m *Manager) validateChannelConfig(channel *core.AlertChannel) error {
	dispatcher, ok := m.dispatchers[channel.Type]
	if !ok {
		return fmt.Errorf("unsupported channel type: %s", channel.Type)
	}
	if err := dispatcher.Validate(channel.Config); err != nil {
		return fmt.Errorf("invalid %s channel config: %w", channel.Type, err)
	}
	return nil
}

// DeleteChannelWithWorkspace removes an alert channel only if it belongs to the given workspace
func (m *Manager) DeleteChannelWithWorkspace(id string, workspace string) error {
	m.mu.RLock()
	ch := m.channels[id]
	m.mu.RUnlock()

	if ch == nil {
		return fmt.Errorf("channel not found: %s", id)
	}
	if ch.WorkspaceID != "" && ch.WorkspaceID != workspace {
		return fmt.Errorf("channel %s does not belong to workspace %s", id, workspace)
	}

	return m.DeleteChannel(id)
}

// DeleteChannel removes an alert channel
func (m *Manager) DeleteChannel(id string) error {
	m.mu.RLock()
	ch := m.channels[id]
	m.mu.RUnlock()

	workspace := "default"
	if ch != nil && ch.WorkspaceID != "" {
		workspace = ch.WorkspaceID
	}

	if m.storage != nil {
		if err := m.storage.DeleteChannel(id, workspace); err != nil {
			m.logger.Warn("Failed to delete channel", "error", err)
			return fmt.Errorf("delete channel: %w", err)
		}
	}

	m.mu.Lock()
	if m.channels[id] == ch {
		delete(m.channels, id)
	}
	m.mu.Unlock()
	return nil
}

// RegisterRule adds or updates an alert rule
func (m *Manager) RegisterRule(rule *core.AlertRule) error {
	m.mu.Lock()
	previous, hadPrevious := m.rules[rule.ID]
	m.rules[rule.ID] = rule
	m.mu.Unlock()

	if m.storage != nil {
		if err := m.storage.SaveRule(rule); err != nil {
			// Undo, as RegisterChannel does: an unsaved rule must not fire on
			// this node alone.
			m.mu.Lock()
			switch {
			case m.rules[rule.ID] != rule:
			case hadPrevious:
				m.rules[rule.ID] = previous
			default:
				delete(m.rules, rule.ID)
			}
			m.mu.Unlock()
			m.logger.Warn("Failed to save rule", "error", err)
			return fmt.Errorf("save rule: %w", err)
		}
	}
	m.mu.Lock()
	m.clearRuleTransitionRetriesLocked(rule.ID)
	m.mu.Unlock()

	m.logger.Info("Rule registered",
		"id", rule.ID,
		"name", rule.Name)

	return nil
}

// DeleteRuleWithWorkspace removes an alert rule only if it belongs to the given workspace
func (m *Manager) DeleteRuleWithWorkspace(id string, workspace string) error {
	m.mu.RLock()
	rule := m.rules[id]
	m.mu.RUnlock()

	if rule == nil {
		return fmt.Errorf("rule not found: %s", id)
	}
	if rule.WorkspaceID != "" && rule.WorkspaceID != workspace {
		return fmt.Errorf("rule %s does not belong to workspace %s", id, workspace)
	}

	return m.DeleteRule(id)
}

// DeleteRule removes an alert rule
func (m *Manager) DeleteRule(id string) error {
	m.mu.RLock()
	rule := m.rules[id]
	m.mu.RUnlock()

	workspace := "default"
	if rule != nil && rule.WorkspaceID != "" {
		workspace = rule.WorkspaceID
	}

	if m.storage != nil {
		if err := m.storage.DeleteRule(id, workspace); err != nil {
			m.logger.Warn("Failed to delete rule", "error", err)
			return fmt.Errorf("delete rule: %w", err)
		}
	}

	m.mu.Lock()
	if m.rules[id] == rule {
		delete(m.rules, id)
		m.clearRuleTransitionRetriesLocked(id)
	}
	m.mu.Unlock()
	return nil
}

// ProcessJudgment evaluates a judgment against alert rules
func (m *Manager) ProcessJudgment(soul *core.Soul, prevStatus core.SoulStatus, judgment *core.Judgment) {
	if soul == nil || judgment == nil {
		return
	}
	// The soul is the authoritative routing context; do not mutate caller state.
	copyJudgment := *judgment
	copyJudgment.WorkspaceID = defaultWorkspace(soul.WorkspaceID)
	copyJudgment.SoulID = soul.ID
	judgment = &copyJudgment
	if m.isSuppressedByMaintenance(soul, time.Now().UTC()) {
		m.mu.Lock()
		m.stats.filteredAlerts++
		var covering []string
		for _, rule := range m.rules {
			if rule.Enabled && m.ruleApplies(rule, soul) {
				covering = append(covering, rule.ID)
			}
		}
		if base := m.maintenanceBaselines[soul.ID]; base == "" || base == core.SoulUnknown {
			if m.maintenanceBaselines == nil {
				m.maintenanceBaselines = make(map[string]core.SoulStatus)
			}
			m.maintenanceBaselines[soul.ID] = prevStatus
		}
		m.discardChangedTransitionRetriesLocked(defaultWorkspace(soul.WorkspaceID), soul.ID, judgment.Status)
		m.mu.Unlock()
		// The alert is suppressed, but the check still happened: a failure
		// counts, so a service still down when the window ends alerts at its
		// next check, and a healthy result ends any run of failures.
		for _, ruleID := range covering {
			m.updateFailureStreak(ruleID, soul.ID, judgment.Status)
		}
		m.noteWorkspaceStatus(soul.WorkspaceID, soul.ID, judgment.Status)
		m.logger.Debug("Alert suppressed by active maintenance window",
			"soul_id", soul.ID,
			"workspace", defaultWorkspace(soul.WorkspaceID))
		return
	}

	// Nobody heard of a change made during maintenance, so the first check
	// after it is compared with the status before it.
	m.mu.Lock()
	if base, ok := m.maintenanceBaselines[soul.ID]; ok {
		prevStatus = base
		delete(m.maintenanceBaselines, soul.ID)
	}
	m.mu.Unlock()

	m.mu.RLock()
	rules := make([]*core.AlertRule, 0, len(m.rules))
	for _, rule := range m.rules {
		rules = append(rules, rule)
	}
	m.mu.RUnlock()

	m.noteRateJudgment(soul, judgment, rules)

	// Flap detection (set by the owning probe engine): while the soul flaps,
	// rule alerts are suppressed and auto-resolve waits; the judgments that
	// start and end flapping send one notice per covering rule instead.
	var flapping bool
	var flapChange string
	var flapBaseline core.SoulStatus
	if judgment.Details != nil {
		flapping, flapChange = judgment.Details.Flapping, judgment.Details.FlapChange
		flapBaseline = judgment.Details.FlapBaseline
	}
	// When flapping ends, rules compare against the status the soul had when
	// it started flapping (the last status alerts acted on), not the previous
	// judgment: a soul that went hard down while flagged otherwise
	// stabilizes dead->dead and its outage would never alert.
	rulePrev := m.flapRulePrev(soul.ID, prevStatus, flapChange, flapBaseline)

	// Check each rule
	for _, rule := range rules {
		if !rule.Enabled {
			m.discardTransitionRetry(rule, soul)
			continue
		}

		// Check if rule applies to this soul
		if !m.ruleApplies(rule, soul) {
			m.discardTransitionRetry(rule, soul)
			continue
		}

		// Update the per-(rule,soul) failure streak BEFORE evaluating
		// conditions — consecutive_failures reads from this. Any non-dead
		// status resets the streak so an alive judgment that breaks the
		// failure chain clears the counter.
		m.updateFailureStreak(rule.ID, soul.ID, judgment.Status)

		// Refresh the per-soul status clock before conditions run, so
		// status_for can measure how long the current status has held.
		statusGeneration := m.noteWorkspaceStatus(soul.WorkspaceID, soul.ID, judgment.Status)

		evaluationPrev := m.transitionRetryPrevious(rule, soul, rulePrev, judgment.Status)
		if flapChange != "" {
			m.enqueueFlapNotice(rule, soul, prevStatus, judgment, flapChange)
		}
		if flapping {
			continue
		}

		// Check conditions
		conditions := rule
		if soul.Type == core.JourneyMonitorType {
			conditions = journeyRule(rule)
		}
		triggered := m.checkConditions(conditions, evaluationPrev, judgment)
		// On a monitor that is up, a rule finds either a problem of its own
		// (slow, certificate) or the news that the monitor is back.
		breach := triggered && judgment.Status == core.SoulAlive && m.isBreach(conditions, evaluationPrev, judgment)
		notice := triggered && judgment.Status == core.SoulAlive && !breach
		if notice && rule.AutoResolve && m.hasOpenIncident(rule.ID, soul) {
			triggered = false // resolving the incident below tells the same
		}
		if !triggered {
			// On a healthy judgment, auto-resolve any open incident for
			// this (rule, soul) pair if the rule has AutoResolve enabled.
			// This is the "recovery" path — rule didn't trigger, but we
			// might still have an open incident from a prior failure.
			if judgment.Status == core.SoulAlive && rule.AutoResolve {
				if m.outbox != nil {
					m.resolveWithOutbox(rule, soul, rulePrev, judgment)
					continue
				}
				if escalated, severity, resolved := m.autoResolveOpenIncident(rule, soul); resolved {
					// One recovery belongs to each incident, even if another
					// incident recovered inside the rule's cooldown window.
					event := &core.AlertEvent{
						ID: generateAlertID(), RuleID: rule.ID, SoulID: soul.ID,
						SoulName: soul.Name, SoulType: soul.Type, WorkspaceID: soul.WorkspaceID,
						Status: core.SoulAlive, PrevStatus: rulePrev, Judgment: judgment,
						Message: judgment.Message, Details: m.extractDetails(judgment),
						Severity: core.SeverityInfo, Timestamp: time.Now().UTC(), AlsoNotify: escalated, Recovered: severity,
					}
					m.enqueueRecovery(rule, event)
					m.forgetFailures(rule.ID, soul)
				}
			}
			continue
		}

		// Create alert event
		severity := rule.Severity
		if severity == "" {
			severity = m.calculateSeverity(judgment)
		}
		event := &core.AlertEvent{
			ID:          generateAlertID(),
			RuleID:      rule.ID,
			SoulID:      soul.ID,
			SoulName:    soul.Name,
			SoulType:    soul.Type,
			WorkspaceID: soul.WorkspaceID,
			Status:      judgment.Status,
			PrevStatus:  evaluationPrev,
			Judgment:    judgment,
			Message:     judgment.Message,
			Details:     m.extractDetails(judgment),
			Severity:    severity,
			Timestamp:   time.Now().UTC(),
			Breach:      breach,
		}
		if breach {
			// The check itself succeeded; the rule says what is wrong.
			event.Message = strings.TrimPrefix(rule.Name+": "+judgment.Message, ": ")
		}
		// Good news needs no incident: nothing would close it, and status page
		// visitors would be told of a problem.
		if notice {
			if m.enqueueAlert(rule, event) {
				m.mu.Lock()
				m.clearCommittedTransitionLocked(rule, soul, event)
				m.mu.Unlock()
			} else {
				m.rememberFailedTransition(rule, soul, event, statusGeneration)
			}
			continue
		}

		// Persist the incident record so operators can ack/resolve it via
		// /api/v1/incidents. Idempotent: if there's already an open
		// incident for this (rule, soul) pair, append the event to it
		// rather than creating a duplicate.
		if m.outbox != nil {
			m.recordIncidentWithOutbox(rule, soul, event, statusGeneration)
		} else {
			m.recordIncident(rule, soul, event)
			m.enqueueAlert(rule, event)
		}
	}
}

// flapRulePrev returns the previous status rules should see. On the
// judgment that stops flapping it is the pre-flap baseline: the one the
// probe engine records (replicated with the judgment, so it survives an
// ownership change), else the prevStatus this manager saw when flapping
// started.
func (m *Manager) flapRulePrev(soulID string, prevStatus core.SoulStatus, change string, baseline core.SoulStatus) core.SoulStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch change {
	case core.FlapStarted:
		if m.flapBaselines == nil {
			m.flapBaselines = make(map[string]core.SoulStatus)
		}
		if baseline == "" {
			baseline = prevStatus
		}
		m.flapBaselines[soulID] = baseline
	case core.FlapStopped:
		if baseline == "" {
			baseline = m.flapBaselines[soulID]
		}
		delete(m.flapBaselines, soulID)
		if baseline != "" {
			return baseline
		}
	}
	return prevStatus
}

// enqueueFlapNotice sends the "flapping started" / "flapping stopped" notice
// for one rule through the normal dedup and dispatch path. Notices do not
// open incidents.
func (m *Manager) enqueueFlapNotice(rule *core.AlertRule, soul *core.Soul, prevStatus core.SoulStatus, judgment *core.Judgment, change string) {
	kind := core.AlertKindFlappingStarted
	severity := core.SeverityWarning
	message := fmt.Sprintf("%s is flapping (current status: %s); status alerts are suppressed until it stabilizes", soul.Name, judgment.Status)
	if change == core.FlapStopped {
		kind = core.AlertKindFlappingStopped
		severity = core.SeverityInfo
		message = fmt.Sprintf("%s stopped flapping; current status: %s", soul.Name, judgment.Status)
	}
	details := m.extractDetails(judgment)
	details["flapping"] = change
	m.enqueueAlert(rule, &core.AlertEvent{
		ID:          generateAlertID(),
		RuleID:      rule.ID,
		Kind:        kind,
		SoulID:      soul.ID,
		SoulName:    soul.Name,
		SoulType:    soul.Type,
		WorkspaceID: soul.WorkspaceID,
		Status:      judgment.Status,
		PrevStatus:  prevStatus,
		Judgment:    judgment,
		Message:     message,
		Details:     details,
		Severity:    severity,
		Timestamp:   time.Now().UTC(),
	})
}

// enqueueAlert keeps a dedup reservation only when the queue accepted the event.
// The reservation is established before publishing to workers, so fast failures
// cannot release it before it has been persisted. It reports false when the
// outbox could not store the event.
func (m *Manager) enqueueAlert(rule *core.AlertRule, event *core.AlertEvent) bool {
	m.dedupMu.Lock()
	defer m.dedupMu.Unlock()
	if m.isDuplicate(rule, event) {
		m.logger.Debug("Alert deduplicated", "rule", rule.Name, "soul_id", event.SoulID)
		return true
	}
	if m.outbox != nil {
		if err := m.persistDelivery(rule, event); err != nil {
			m.outboxPersistFailed.Add(1)
			m.releaseDedupLocked(event)
			m.logger.Error("Failed to persist notification", "soul_id", event.SoulID, "error", err)
			return false
		}
		m.persistDedup(event)
		return true
	}
	if m.retries == nil {
		m.persistDedup(event) // a clustered node shares it with the notification
	}
	event.Claimed = true
	select {
	case m.queue <- event:
	default:
		m.queueDropped.Add(1)
		m.releaseDedupLocked(event)
		m.logger.Warn("Alert queue full, dropping event", "soul_id", event.SoulID)
	}
	return true
}

// maxIncidentEvents bounds an incident's event list. Adding an event saves the
// whole incident, so without a bound a long outage with changing messages costs
// more disk and memory with each check.
const maxIncidentEvents = 50

// appendIncidentEvent returns a new list ending in event. Beyond the bound it
// keeps the event that opened the incident and the most recent ones.
func appendIncidentEvent(events []core.AlertEvent, event core.AlertEvent) []core.AlertEvent {
	if len(events) < maxIncidentEvents {
		return append(append(make([]core.AlertEvent, 0, len(events)+1), events...), event)
	}
	kept := make([]core.AlertEvent, 0, maxIncidentEvents)
	kept = append(kept, events[0])
	kept = append(kept, events[len(events)-(maxIncidentEvents-2):]...)
	return append(kept, event)
}

// repeatsLastEvent reports whether event says nothing the incident's last event
// does not. A monitor that stays down produced such an event on every check:
// the incident, up to 60 kB, was saved and replicated each time, and the
// repeats pushed the real changes out of the bounded list. Every check remains
// in the monitor's own history.
func repeatsLastEvent(events []core.AlertEvent, event *core.AlertEvent) bool {
	if len(events) == 0 {
		return false
	}
	last := &events[len(events)-1]
	return last.Status == event.Status && last.Severity == event.Severity && last.Message == event.Message
}

func (m *Manager) markIncidentSaved(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.unsavedIncidents[id] = true
		m.dropUnsavedTwinsLocked()
	} else {
		delete(m.unsavedIncidents, id)
	}
}

// dropUnsavedTwinsLocked forgets an incident only this node knows once another
// node's open incident for the same rule and monitor is here: both tell of one
// outage. Caller holds mu.
func (m *Manager) dropUnsavedTwinsLocked() {
	if m.retries == nil {
		return
	}
	for id := range m.unsavedIncidents {
		own := m.incidents[id]
		if own == nil {
			delete(m.unsavedIncidents, id)
			continue
		}
		for otherID, other := range m.incidents {
			if otherID != id && !m.unsavedIncidents[otherID] && other.RuleID == own.RuleID && other.SoulID == own.SoulID && other.Status != core.IncidentResolved {
				delete(m.incidents, id)
				delete(m.unsavedIncidents, id)
				break
			}
		}
	}
}

// recordIncident creates a new open Incident if none exists for the given
// (rule, soul) pair, or appends the event to the existing one. Always
// persists via storage so the REST API at /api/v1/incidents reflects
// reality. Without this, alert rules fire and notifications dispatch but
// the incident inbox stays empty forever.
func (m *Manager) recordIncident(rule *core.AlertRule, soul *core.Soul, event *core.AlertEvent) {
	release := m.lockStandaloneIncidentWrite()
	m.mu.Lock()
	for _, inc := range m.incidents {
		if inc.RuleID == rule.ID && inc.SoulID == soul.ID && inc.Status != core.IncidentResolved {
			repeat := repeatsLastEvent(inc.Events, event)
			if repeat && !m.unsavedIncidents[inc.ID] {
				m.mu.Unlock()
				release()
				return
			}
			// Open incident already exists — append the event for audit.
			if !repeat {
				inc.Events = appendIncidentEvent(inc.Events, *event)
			}
			incToSave := listedIncident(inc)
			m.mu.Unlock()
			if m.storage != nil {
				err := m.storage.SaveIncident(incToSave)
				m.markIncidentSaved(incToSave.ID, err)
				if err != nil {
					m.logger.Error("Failed to update incident with new event",
						"incident_id", incToSave.ID, "error", err)
				}
			}
			release()
			return
		}
	}
	incident := &core.Incident{
		ID:          generateIncidentID(),
		RuleID:      rule.ID,
		SoulID:      soul.ID,
		SoulName:    soul.Name,
		SoulType:    soul.Type,
		WorkspaceID: soul.WorkspaceID,
		Status:      core.IncidentOpen,
		Severity:    event.Severity,
		StartedAt:   event.Timestamp,
		Events:      []core.AlertEvent{*event},
	}
	m.incidents[incident.ID] = incident
	notify := m.incidentNotifier(incident)
	incToSave := listedIncident(incident)
	m.mu.Unlock()

	if m.storage != nil {
		err := m.storage.SaveIncident(incToSave)
		m.markIncidentSaved(incident.ID, err)
		if err != nil {
			m.logger.Error("Failed to create incident",
				"soul_id", soul.ID, "rule_id", rule.ID, "error", err)
		}
	}
	release()
	notify()
	m.logger.Info("Incident opened",
		"incident_id", incident.ID,
		"soul_id", soul.ID,
		"rule_id", rule.ID,
		"severity", incident.Severity)
}

// autoResolveOpenIncident marks the open incidents of the given (rule, soul)
// resolved with "auto-resolved" as the resolver, when the rule has
// AutoResolve=true and the soul has recovered. There is one, unless two nodes
// opened one each while the cluster was divided; they end together, with one
// recovery. It returns the channels the incidents were escalated to. A
// clustered node that cannot save this leaves the incident open: the next
// healthy check, here or on the node that takes over, resolves it.
func (m *Manager) autoResolveOpenIncident(rule *core.AlertRule, soul *core.Soul) (escalated []string, severity core.Severity, resolved bool) {
	m.mu.Lock()
	var open []*core.Incident
	for _, inc := range m.incidents {
		if inc.RuleID == rule.ID && inc.SoulID == soul.ID && inc.Status != core.IncidentResolved {
			open = append(open, inc)
		}
	}
	m.mu.Unlock()
	for _, target := range open {
		if m.autoResolveIncident(target) {
			escalated = append(escalated, escalatedChannels(rule, target)...)
			severity, resolved = target.Severity, true
		}
	}
	return escalated, severity, resolved
}

func (m *Manager) autoResolveIncident(target *core.Incident) bool {
	m.mu.Lock()
	if target.Status == core.IncidentResolved {
		m.mu.Unlock()
		return false
	}
	before := *target
	now := time.Now().UTC()
	target.Status = core.IncidentResolved
	target.ResolvedAt = &now
	target.ResolvedBy = "auto-resolved"
	incToSave := listedIncident(target)
	notify := m.incidentNotifier(target)
	m.mu.Unlock()

	if m.storage != nil {
		if err := m.storage.SaveIncident(incToSave); err != nil {
			m.logger.Error("Failed to save auto-resolved incident",
				"incident_id", incToSave.ID, "error", err)
			if m.retries != nil {
				m.mu.Lock()
				target.Status, target.ResolvedAt, target.ResolvedBy = before.Status, before.ResolvedAt, before.ResolvedBy
				m.mu.Unlock()
				return false
			}
		}
	}
	m.mu.Lock()
	m.stats.resolvedAlerts++
	delete(m.unsavedIncidents, target.ID)
	m.mu.Unlock()
	notify()
	m.logger.Info("Incident auto-resolved",
		"incident_id", incToSave.ID,
		"soul_id", incToSave.SoulID,
		"rule_id", incToSave.RuleID)
	return true
}

func (m *Manager) isSuppressedByMaintenance(soul *core.Soul, now time.Time) bool {
	if m.storage == nil {
		return false
	}
	storage, ok := m.storage.(maintenanceWindowStorage)
	if !ok {
		return false
	}
	windows, err := storage.ListMaintenanceWindows()
	if err != nil {
		m.logger.Warn("Failed to list maintenance windows", "error", err)
		return false
	}
	return core.SoulInMaintenance(windows, soul, now)
}

func defaultWorkspace(workspace string) string {
	if workspace == "" {
		return "default"
	}
	return workspace
}

// worker processes alert events
func (m *Manager) worker() {
	for {
		select {
		case <-m.stopCh:
			return
		case event := <-m.queue:
			m.dispatch(event)
		}
	}
}

// dispatch sends an alert through appropriate channels
func (m *Manager) dispatch(event *core.AlertEvent) {
	m.notifyAlert(event)

	m.mu.RLock()
	channels := make([]*core.AlertChannel, 0, len(m.channels))
	if event.RuleID != "" {
		// A rule's alerts go only to the channels the rule names. A rule
		// deleted while its event was queued routes nowhere.
		if rule := m.rules[event.RuleID]; rule != nil {
			seen := make(map[string]struct{}, len(rule.Channels))
			for _, id := range slices.Concat(rule.Channels, event.AlsoNotify) {
				if _, dup := seen[id]; dup {
					continue
				}
				seen[id] = struct{}{}
				if ch := m.channels[id]; ch != nil {
					channels = append(channels, ch)
				}
			}
		}
	} else {
		for _, ch := range m.channels {
			channels = append(channels, ch)
		}
	}
	m.mu.RUnlock()

	if event.RuleID != "" && len(channels) == 0 {
		m.logger.Warn("Alert has no deliverable channel: rule names no existing channel",
			"rule", event.RuleID,
			"soul_id", event.SoulID)
	}

	// Process channels concurrently with a semaphore to limit goroutines
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10) // Limit concurrent dispatchers

	// attempted counts sends actually started and delivered those that
	// succeeded. Only a send that ran and failed
	// releases the dedup entry (see below).
	var deliveredMu sync.Mutex
	attempted, delivered := 0, 0
	var shared []*core.AlertChannel // cluster mode: sent together below

	for _, channel := range channels {
		// Workspace isolation: only dispatch to channels in the same workspace
		// as the event. Both empty → "default" for backwards compat.
		eventWs := event.WorkspaceID
		if eventWs == "" {
			eventWs = "default"
		}
		channelWs := channel.WorkspaceID
		if channelWs == "" {
			channelWs = "default"
		}
		if channelWs != eventWs {
			continue
		}

		// Filters may select the destination type, so populate the private
		// per-channel routing fields before evaluating them. Keeping this copy
		// channel-local also prevents concurrent dispatchers racing on the event.
		channelEvent := *event
		channelEvent.ChannelID = channel.ID
		channelEvent.ChannelType = channel.Type
		if !wantsEvent(channel, &channelEvent) {
			m.mu.Lock()
			m.stats.filteredAlerts++
			m.mu.Unlock()
			continue
		}

		// Check rate limiting
		if m.isRateLimited(channel, event) {
			m.mu.Lock()
			m.stats.rateLimitedAlerts++
			m.mu.Unlock()
			m.logger.Debug("Rate limited",
				"channel", channel.ID,
				"soul_id", event.SoulID)
			continue
		}

		if m.retries != nil {
			shared = append(shared, channel)
			continue
		}
		attempted++
		wg.Add(1)
		sem <- struct{}{}

		go func(ch *core.AlertChannel, channelEvent core.AlertEvent) {
			defer wg.Done()
			defer func() { <-sem }()

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := m.sendToChannel(ctx, &channelEvent, ch)
			cancel()

			if err != nil {
				m.logger.Error("Failed to send alert",
					"channel", ch.ID,
					"error", err)
			} else {
				deliveredMu.Lock()
				delivered++
				deliveredMu.Unlock()
				m.logger.Debug("Alert sent",
					"channel", ch.ID,
					"soul_id", event.SoulID)
			}
		}(channel, channelEvent)
	}

	wg.Wait()

	if m.retries != nil {
		if len(shared) > 0 {
			m.dispatchShared(event, shared)
		} else {
			m.persistDedup(event)
		}
		return
	}

	// An alert whose every send failed was never delivered, so it must not
	// consume the dedup window: isDuplicate's contract is to suppress alerts the
	// operator has already been told about. Leaving the entry in place meant one
	// transient channel outage swallowed the notification for the whole window
	// (rule cooldown, default 5 minutes), so nobody was told the service was down.
	//
	// When no send was attempted at all (the rule names no existing channel, or
	// every channel was filtered, disabled, in another workspace or rate
	// limited) retrying cannot succeed. Releasing then would rerun the whole
	// alert path, event and incident writes included, on every check instead of
	// once per cooldown, so the entry stays.
	deliveredMu.Lock()
	sent := delivered
	deliveredMu.Unlock()
	if attempted > 0 && sent == 0 {
		m.releaseDedup(event)
	}
}

// releaseDedup drops the entry isDuplicate recorded for this event, so an
// undelivered alert can be attempted again on the next judgment.
func (m *Manager) releaseDedup(event *core.AlertEvent) {
	m.dedupMu.Lock()
	defer m.dedupMu.Unlock()
	m.releaseDedupLocked(event)
}

func (m *Manager) releaseDedupLocked(event *core.AlertEvent) {
	if event == nil || event.RuleID == "" {
		return
	}
	key := dedupKey(event.RuleID, event.SoulID, dedupStatus(event))
	m.history.Mu.Lock()
	owner, owns := m.dedupClaims[key]
	if !owns || owner != event.ID {
		m.history.Mu.Unlock()
		return
	}
	delete(m.dedupClaims, key)
	delete(m.history.Entries, key)
	m.history.Mu.Unlock()
	if store, ok := m.storage.(DedupStateStore); ok {
		if err := store.DeleteDedupState(defaultWorkspace(event.WorkspaceID), key); err != nil {
			m.logger.Warn("Failed to share released dedup state", "key", key, "error", err)
		}
	}
}

// forgetFailures ends the cooldown of an outage whose recovery was announced.
// Without it, a new outage inside the cooldown stayed silent and "up" was the
// last thing anyone heard.
func (m *Manager) forgetFailures(ruleID string, soul *core.Soul) {
	m.dedupMu.Lock()
	defer m.dedupMu.Unlock()
	for _, status := range []core.SoulStatus{core.SoulDead, core.SoulDegraded, core.SoulUnknown, core.SoulAlive} {
		key := dedupKey(ruleID, soul.ID, status)
		m.history.Mu.Lock()
		_, exists := m.history.Entries[key]
		delete(m.dedupClaims, key)
		delete(m.history.Entries, key)
		m.history.Mu.Unlock()
		if store, ok := m.storage.(DedupStateStore); ok && exists {
			if err := store.DeleteDedupState(defaultWorkspace(soul.WorkspaceID), key); err != nil {
				m.logger.Warn("Failed to share released dedup state", "key", key, "error", err)
			}
		}
	}
}

// sendToChannel sends an alert to a specific channel
func (m *Manager) sendToChannel(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	dispatcher, ok := m.dispatchers[channel.Type]
	if !ok {
		return fmt.Errorf("no dispatcher for channel type: %s", channel.Type)
	}

	// Track attempt
	event.ChannelID = channel.ID
	event.ChannelType = channel.Type

	// Update statistics
	m.mu.Lock()
	m.stats.totalAlerts++
	m.stats.lastAlertTime = time.Now()
	m.stats.verdictsBySeverity[string(event.Severity)]++
	m.mu.Unlock()

	// Build retry policy from channel config
	policy := channel.RetryPolicy
	if policy.MaxRetries <= 0 {
		policy.MaxRetries = 1
	}
	initialWait := policy.InitialWait.Duration
	if initialWait <= 0 {
		initialWait = 1 * time.Second
	}
	maxWait := policy.MaxWait.Duration
	if maxWait <= 0 {
		maxWait = 5 * time.Minute
	}

	var lastErr error
	maxAttempts := uint(policy.MaxRetries)
	if policy.Backoff == "exponential" {
		ebo := backoff.NewExponentialBackOff()
		ebo.InitialInterval = initialWait
		ebo.MaxInterval = maxWait
		ebo.Reset()
		_, lastErr = backoff.Retry[error](ctx, func() (error, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, dispatcher.Send(ctx, event, channel)
		}, backoff.WithMaxTries(maxAttempts), backoff.WithBackOff(ebo))
	} else {
		wait := min(initialWait, maxWait)
		for attempt := uint(0); attempt < maxAttempts; attempt++ {
			// Check context before sending
			if ctx.Err() != nil {
				lastErr = ctx.Err()
				break
			}
			lastErr = dispatcher.Send(ctx, event, channel)
			if lastErr == nil {
				break
			}
			if attempt+1 < maxAttempts {
				// Wait before next retry, but stop early if context is cancelled
				select {
				case <-ctx.Done():
					lastErr = ctx.Err()
					goto done
				case <-time.After(wait):
					// continue to next attempt
				}
			}
		}
	}
done:

	// Track result
	m.mu.Lock()
	if lastErr != nil {
		m.stats.failedAlerts++
	} else {
		m.stats.sentAlerts++
	}
	m.mu.Unlock()

	return lastErr
}

// TestChannel sends a synthetic notification through a configured channel.
func (m *Manager) TestChannel(ctx context.Context, id string, workspace string) error {
	channel, err := m.GetChannel(id)
	if err != nil {
		return err
	}
	if channel == nil {
		return fmt.Errorf("channel not found: %s", id)
	}
	if workspace == "" {
		workspace = "default"
	}
	channelWorkspace := channel.WorkspaceID
	if channelWorkspace == "" {
		channelWorkspace = "default"
	}
	if channelWorkspace != workspace {
		return fmt.Errorf("channel %s does not belong to workspace %s", id, workspace)
	}

	event := &core.AlertEvent{
		ID:          core.GenerateID(),
		ChannelID:   id,
		SoulID:      "test",
		SoulName:    "AnubisWatch Test",
		WorkspaceID: channelWorkspace,
		Status:      core.SoulDegraded,
		Severity:    core.SeverityInfo,
		Message:     "This is a test notification from AnubisWatch.",
		Details: map[string]string{
			"channel": channel.Name,
			"purpose": "configuration test",
		},
		Timestamp: time.Now(),
	}

	return m.sendToChannel(ctx, event, channel)
}

// registerDispatchers registers all built-in channel dispatchers
func (m *Manager) registerDispatchers() {
	m.dispatchers[core.ChannelSlack] = &SlackDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelDiscord] = &DiscordDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelTelegram] = &TelegramDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelSMS] = &SMSDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelEmail] = &EmailDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelPagerDuty] = &PagerDutyDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelOpsGenie] = &OpsGenieDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelNtfy] = &NtfyDispatcher{logger: m.logger}
	m.dispatchers[core.ChannelWebHook] = &WebHookDispatcher{logger: m.logger}
}

// ruleApplies checks if a rule applies to a soul
func (m *Manager) ruleApplies(rule *core.AlertRule, soul *core.Soul) bool {
	// A rule belongs to one workspace (empty means "default", as in dispatch):
	// it must never fire for, or open incidents on, another workspace's souls.
	if workspaceOrDefault(rule.WorkspaceID) != workspaceOrDefault(soul.WorkspaceID) {
		return false
	}
	scope := rule.Scope

	// When Type is unset, infer from which sub-field is populated. This
	// matches the API client's natural shape (`{"scope":{"soul_ids":[...]}}`)
	// and avoids a footgun where the rule is silently never matched.
	scopeType := scope.Type
	if scopeType == "" {
		switch {
		case len(scope.SoulIDs) > 0:
			scopeType = "specific"
		case len(scope.Tags) > 0:
			scopeType = "tag"
		case len(scope.SoulTypes) > 0:
			scopeType = "type"
		default:
			// Empty scope means "applies to every soul" (the simplest rule
			// shape), so default to all rather than silently rejecting.
			scopeType = "all"
		}
	}

	switch scopeType {
	case "all":
		return true
	case "specific":
		for _, id := range scope.SoulIDs {
			if id == soul.ID {
				return true
			}
		}
		return false
	case "tag":
		for _, tag := range scope.Tags {
			for _, soulTag := range soul.Tags {
				if tag == soulTag {
					return true
				}
			}
		}
		return false
	case "type":
		for _, t := range scope.SoulTypes {
			if string(soul.Type) == t {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// updateFailureStreak increments the per-(rule,soul) failure counter on a
// dead status and resets it on any other status. Bounded growth: capped at
// 1_000_000 so a permanently-down soul can't overflow int.
func (m *Manager) updateFailureStreak(ruleID, soulID string, status core.SoulStatus) {
	key := ruleID + ":" + soulID
	m.mu.Lock()
	defer m.mu.Unlock()
	if status == core.SoulDead {
		if m.failureStreak[key] < 1_000_000 {
			m.failureStreak[key]++
		}
	} else {
		delete(m.failureStreak, key)
	}
}

// failureStreakCount returns the current consecutive-failure count for the
// given rule+soul pair, used by checkConditions.
func (m *Manager) failureStreakCount(ruleID, soulID string) int {
	key := ruleID + ":" + soulID
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.failureStreak[key]
}

// noteWorkspaceStatus records when a soul first entered its current status, restarting
// the dwell clock whenever the status changes. Callers must invoke it once per
// judgment, before conditions are evaluated.
func (m *Manager) noteWorkspaceStatus(workspace, soulID string, status core.SoulStatus) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Lazy-init: Manager is also built as a struct literal in some callers,
	// which bypasses NewManager's map initialisation.
	if m.statusSince == nil {
		m.statusSince = make(map[string]statusHold)
	}
	workspace = defaultWorkspace(workspace)
	if hold, ok := m.statusSince[soulID]; ok && defaultWorkspace(hold.WorkspaceID) == workspace && hold.Status == status {
		return hold.Generation
	}
	m.statusGeneration++
	m.statusSince[soulID] = statusHold{Status: status, Since: time.Now(), Generation: m.statusGeneration, WorkspaceID: workspace}
	return m.statusGeneration
}

// statusHeldFor reports whether the soul has been in its current status for at
// least the requested dwell time. A non-positive dwell preserves the original
// instantaneous behaviour.
func (m *Manager) statusHeldFor(soulID string, status core.SoulStatus, dwell time.Duration) bool {
	if dwell <= 0 {
		return true
	}
	m.mu.RLock()
	hold, ok := m.statusSince[soulID]
	m.mu.RUnlock()
	if !ok || hold.Status != status {
		return false
	}
	return time.Since(hold.Since) >= dwell
}

// statusForCondition implements the status_for condition: the judgment's status
// must match, and it must have held for at least the configured Duration.
// AlertCondition.Duration is documented as "for status_for"
// (internal/core/verdict.go) and is settable through the REST API, so a rule
// asking to wait before paging must actually wait.
func (m *Manager) statusForCondition(cond core.AlertCondition, judgment *core.Judgment) bool {
	if string(judgment.Status) != cond.Status {
		return false
	}
	return m.statusHeldFor(judgment.SoulID, judgment.Status, cond.Duration.Duration)
}

// checkConditions checks if alert conditions are met
func (m *Manager) checkConditions(rule *core.AlertRule, prevStatus core.SoulStatus, judgment *core.Judgment) bool {
	for _, cond := range rule.Conditions {
		switch cond.Type {
		case "consecutive_failures":
			// failureStreak is updated by ProcessJudgment before this runs;
			// here we only read the accumulated count and compare to
			// threshold. The streak is keyed by ruleID+soulID so multiple
			// rules can independently track the same soul.
			if m.failureStreakCount(rule.ID, judgment.SoulID) >= max(cond.Threshold, 1) {
				return true
			}
		case "status_change":
			if statusChanged(cond, prevStatus, judgment.Status) {
				return true
			}
		case "status_for":
			if m.statusForCondition(cond, judgment) {
				return true
			}
		case "failure_rate":
			if m.failureRateCondition(cond, judgment) {
				return true
			}
		case "percentage":
			if m.percentageCondition(cond, judgment) {
				return true
			}
		case "degraded":
			if judgment.Status == core.SoulDegraded {
				return true
			}
		case "recovery":
			if prevStatus == core.SoulDead && judgment.Status == core.SoulAlive {
				return true
			}
		case "anomaly":
			if m.checkAnomaly(cond, judgment) {
				return true
			}
		case "threshold":
			if m.evaluateCondition(rule.ID, cond, prevStatus, judgment) {
				return true
			}
		case "compound":
			if m.checkCompound(rule.ID, cond, prevStatus, judgment) {
				return true
			}
		}
	}

	return false
}

// isRateLimited checks if an alert is rate limited
func (m *Manager) isRateLimited(channel *core.AlertChannel, event *core.AlertEvent) bool {
	if !channel.RateLimit.Enabled {
		return false
	}

	// Build grouping key. The "ratelimit:" prefix lets the record be shared
	// like dedup records (persistHistoryEntry), so a node that takes a soul
	// over keeps counting the window instead of starting from zero.
	key := rateLimitKey(channel.ID, event.SoulID, channel.RateLimit.GroupingKey)

	limited, snapshot := m.rateLimitStep(key, channel, event)
	m.persistHistoryEntry(event.WorkspaceID, snapshot)
	return limited
}

func rateLimitKey(channelID, soulID, groupingKey string) string {
	return fmt.Sprintf("ratelimit:%s:%s:%s", channelID, soulID, groupingKey)
}

// rateLimitStep updates the rate-limit window for key and reports whether
// this alert exceeds it, returning a copy of the updated record.
func (m *Manager) rateLimitStep(key string, channel *core.AlertChannel, event *core.AlertEvent) (bool, core.AlertHistoryEntry) {
	m.history.Mu.Lock()
	defer m.history.Mu.Unlock()

	now := time.Now()
	entry, exists := m.history.Entries[key]
	if !exists {
		// First alert for this group
		entry = &core.AlertHistoryEntry{
			Key:        key,
			ChannelID:  channel.ID,
			Count:      1,
			FirstSent:  now,
			LastSent:   now,
			SoulStatus: event.Status,
		}
		m.history.Entries[key] = entry
		return false, *entry
	}

	// Check if window has expired
	if now.Sub(entry.FirstSent) > channel.RateLimit.Window.Duration {
		// Reset window
		entry.Count = 1
		entry.FirstSent = now
		entry.LastSent = now
		return false, *entry
	}

	// Check limit
	if entry.Count >= channel.RateLimit.MaxAlerts {
		entry.LastSent = now
		return true, *entry
	}

	// Increment count
	entry.Count++
	entry.LastSent = now
	return false, *entry
}

// isDuplicate checks if an identical alert was recently sent (deduplication)
func (m *Manager) isDuplicate(rule *core.AlertRule, event *core.AlertEvent) (duplicate bool) {
	// Build dedup key: rule + soul + status
	key := dedupKey(rule.ID, event.SoulID, dedupStatus(event))
	status := dedupStatus(event)

	m.history.Mu.Lock()
	defer m.history.Mu.Unlock()

	defer func() {
		if !duplicate {
			if m.dedupClaims == nil {
				m.dedupClaims = make(map[string]string)
			}
			m.dedupClaims[key] = event.ID
		}
	}()

	// The failure rate stays high for a while after a failed check. Good checks
	// in between are part of the outage already reported.
	if event.Breach {
		window := rule.Cooldown.Duration
		if window == 0 {
			window = 5 * time.Minute
		}
		for _, worse := range []core.SoulStatus{core.SoulDead, core.SoulDegraded} {
			if entry := m.history.Entries[dedupKey(rule.ID, event.SoulID, worse)]; entry != nil && time.Since(entry.LastSent) < window {
				return true
			}
		}
	}

	entry, exists := m.history.Entries[key]
	if !exists {
		// First alert for this dedup key
		m.history.Entries[key] = &core.AlertHistoryEntry{
			Key:        key,
			ChannelID:  rule.ID,
			Count:      1,
			FirstSent:  time.Now(),
			LastSent:   time.Now(),
			SoulStatus: status,
		}
		return false
	}

	// Check if dedup window has expired (use rule cooldown as dedup window)
	dedupWindow := rule.Cooldown.Duration
	if dedupWindow == 0 {
		dedupWindow = 5 * time.Minute // Default 5 minute dedup window
	}

	if time.Since(entry.LastSent) >= dedupWindow {
		// Window expired, allow alert
		entry.FirstSent = time.Now()
		entry.LastSent = time.Now()
		entry.Count = 1
		return false
	}

	// Within dedup window - check if status changed
	if entry.SoulStatus != status {
		// Status changed, allow alert
		entry.FirstSent = time.Now()
		entry.LastSent = time.Now()
		entry.Count = 1
		entry.SoulStatus = status
		return false
	}

	// Duplicate alert within window
	return true
}

// extractDetails extracts relevant details from a judgment
func (m *Manager) extractDetails(judgment *core.Judgment) map[string]string {
	details := make(map[string]string)

	if judgment.StatusCode > 0 {
		details["status_code"] = fmt.Sprintf("%d", judgment.StatusCode)
	}
	if judgment.Duration > 0 {
		details["duration"] = judgment.Duration.String()
	}
	if judgment.TLSInfo != nil {
		details["tls_protocol"] = judgment.TLSInfo.Protocol
		details["tls_cipher"] = judgment.TLSInfo.CipherSuite
		details["tls_expiry"] = fmt.Sprintf("%d days", judgment.TLSInfo.DaysUntilExpiry)
	}

	return details
}

// calculateSeverity determines the severity of an alert
func (m *Manager) calculateSeverity(judgment *core.Judgment) core.Severity {
	switch judgment.Status {
	case core.SoulDead:
		return core.SeverityCritical
	case core.SoulDegraded:
		return core.SeverityWarning
	default:
		return core.SeverityInfo
	}
}

// checkAnomaly checks if the current judgment deviates significantly from baseline.
// It uses the results of earlier checks to compute mean and standard deviation, then
// triggers if the current value exceeds mean ± (stdDev * anomalyStdDev).
func (m *Manager) checkAnomaly(cond core.AlertCondition, judgment *core.Judgment) bool {
	// Determine which metric to check
	metric := cond.Metric
	if metric == "" {
		metric = "latency"
	}

	// Get current value
	var currentValue float64
	switch metric {
	case "latency", "latency_ms", "duration":
		currentValue = float64(judgment.Duration) / float64(time.Millisecond)
	case "status_code":
		currentValue = float64(judgment.StatusCode)
	default:
		return false
	}

	history := m.anomalyHistory(cond, judgment)
	if len(history) < 3 {
		// Not enough history: use a fixed threshold if there is one. Without
		// anything to compare with, nothing is unusual.
		threshold, _ := cond.NumericValue()
		return threshold > 0 && m.compareFloatValue(currentValue, cond.Operator, threshold)
	}

	// Compute baseline statistics from history
	values := make([]float64, 0, len(history))
	for _, past := range history {
		var val float64
		switch metric {
		case "latency", "latency_ms", "duration":
			val = float64(past.Duration) / float64(time.Millisecond)
		case "status_code":
			val = float64(past.StatusCode)
		}
		if val > 0 {
			values = append(values, val)
		}
	}

	if len(values) < 2 {
		// Events without measurements cannot establish a baseline.
		if threshold, _ := cond.NumericValue(); threshold > 0 {
			return m.compareFloatValue(currentValue, cond.Operator, threshold)
		}
		return false
	}

	// Calculate mean
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))

	// Calculate standard deviation (population std dev)
	var sqSum float64
	for _, v := range values {
		diff := v - mean
		sqSum += diff * diff
	}
	stdDev := 0.0
	if len(values) > 0 {
		variance := sqSum / float64(len(values))
		stdDev = math.Sqrt(variance)
	}

	// Determine threshold: mean ± (stdDev * anomalyStdDev)
	anomalyStdDev := cond.AnomalyStdDev
	if anomalyStdDev <= 0 {
		anomalyStdDev = 2.0 // Default: 2 standard deviations
	}

	upperBound := mean + (stdDev * anomalyStdDev)
	lowerBound := mean - (stdDev * anomalyStdDev)
	if lowerBound < 0 {
		lowerBound = 0
	}

	// Check if current value is outside bounds
	return currentValue > upperBound || (currentValue < lowerBound && lowerBound > 0)
}

// anomalyHistory returns the checks before judgment. It looks back over the
// condition's window; by default an hour, or a day for a monitor checked too
// rarely to have a baseline by then.
func (m *Manager) anomalyHistory(cond core.AlertCondition, judgment *core.Judgment) []*core.Judgment {
	if m.storage == nil {
		return nil
	}
	store, ok := m.storage.(JudgmentHistoryStore)
	if !ok {
		var past []*core.Judgment
		events, err := m.storage.ListEvents(judgment.SoulID, 100)
		if err != nil {
			return nil
		}
		for _, event := range events {
			if event != nil && event.Judgment != nil {
				past = append(past, event.Judgment)
			}
		}
		return past
	}
	windows := []time.Duration{time.Hour, 24 * time.Hour}
	if cond.Window.Duration > 0 {
		windows = []time.Duration{cond.Window.Duration}
	}
	end := judgmentTime(judgment)
	var past []*core.Judgment
	for _, window := range windows {
		stored, err := store.ListAlertJudgments(defaultWorkspace(judgment.WorkspaceID), judgment.SoulID, end.Add(-window), end)
		if err != nil {
			m.logger.Warn("Failed to read check history", "soul_id", judgment.SoulID, "error", err)
			return nil
		}
		past = past[:0]
		for _, j := range stored {
			// The check itself may be stored already. A failed one says nothing
			// about how a working service responds.
			if j != nil && j.Timestamp.Before(end) && (judgment.ID == "" || j.ID != judgment.ID) && j.Status != core.SoulDead {
				past = append(past, j)
			}
		}
		if len(past) >= 20 {
			break
		}
	}
	return past
}

// statusChanged implements status_change; an empty side stands for any status.
func statusChanged(cond core.AlertCondition, previous, current core.SoulStatus) bool {
	return previous != current &&
		(cond.From == "" || cond.From == string(previous)) &&
		(cond.To == "" || cond.To == string(current))
}

// isBreach reports whether a rule that holds for a monitor that is up holds
// for another reason than the monitor being up.
func (m *Manager) isBreach(rule *core.AlertRule, previous core.SoulStatus, judgment *core.Judgment) bool {
	measured := *rule
	measured.Conditions = slices.DeleteFunc(slices.Clone(rule.Conditions), aboutStatus)
	return m.checkConditions(&measured, previous, judgment)
}

func aboutStatus(cond core.AlertCondition) bool {
	switch cond.Type {
	case "recovery", "status_change", "status_for":
		return true
	case "compound":
		return slices.ContainsFunc(cond.SubConditions, aboutStatus)
	}
	return false
}

func (m *Manager) hasOpenIncident(ruleID string, soul *core.Soul) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inc := range m.incidents {
		if inc.RuleID == ruleID && inc.SoulID == soul.ID && inc.Status != core.IncidentResolved &&
			workspaceOrDefault(inc.WorkspaceID) == workspaceOrDefault(soul.WorkspaceID) {
			return true
		}
	}
	return false
}

// checkCompound evaluates compound conditions (AND/OR of sub-conditions).
func (m *Manager) checkCompound(ruleID string, cond core.AlertCondition, prevStatus core.SoulStatus, judgment *core.Judgment) bool {
	if len(cond.SubConditions) == 0 {
		return false
	}

	logic := cond.Logic
	if logic == "" {
		logic = "and"
	}

	matchedCount := 0
	for _, subCond := range cond.SubConditions {
		if m.evaluateCondition(ruleID, subCond, prevStatus, judgment) {
			matchedCount++
		}
	}

	switch logic {
	case "and":
		return matchedCount == len(cond.SubConditions)
	case "or":
		return matchedCount > 0
	case "majority":
		return matchedCount > len(cond.SubConditions)/2
	case "at_least":
		threshold := cond.Threshold
		if threshold <= 0 {
			threshold = 1
		}
		return matchedCount >= threshold
	default:
		return matchedCount == len(cond.SubConditions)
	}
}

// evaluateCondition evaluates a single condition (used by compound).
func (m *Manager) evaluateCondition(ruleID string, cond core.AlertCondition, prevStatus core.SoulStatus, judgment *core.Judgment) bool {
	switch cond.Type {
	case "compound":
		return m.checkCompound(ruleID, cond, prevStatus, judgment)
	case "consecutive_failures":
		return m.failureStreakCount(ruleID, judgment.SoulID) >= max(cond.Threshold, 1)
	case "status_change":
		return statusChanged(cond, prevStatus, judgment.Status)
	case "status_for":
		return m.statusForCondition(cond, judgment)
	case "failure_rate":
		return m.failureRateCondition(cond, judgment)
	case "percentage":
		return m.percentageCondition(cond, judgment)
	case "degraded":
		return judgment.Status == core.SoulDegraded
	case "recovery":
		return prevStatus == core.SoulDead && judgment.Status == core.SoulAlive
	case "anomaly":
		return m.checkAnomaly(cond, judgment)
	case "threshold":
		// Metric-based threshold. An unset metric means latency, as in
		// checkAnomaly. A metric this engine does not measure never fires:
		// reading it as latency made e.g. `cpu > 90` page on every check
		// slower than 90ms and stay silent on a real CPU problem.
		var currentValue float64
		switch cond.Metric {
		case "", "latency", "latency_ms", "duration":
			currentValue = float64(judgment.Duration) / float64(time.Millisecond)
		case "status_code":
			currentValue = float64(judgment.StatusCode)
		case "tls_expiry_days", "tls_days_until_expiry":
			// Checks without certificate data cannot breach an expiry threshold.
			if judgment.TLSInfo == nil {
				return false
			}
			currentValue = float64(judgment.TLSInfo.DaysUntilExpiry)
		default:
			return false
		}
		threshold, ok := cond.NumericValue()
		return ok && m.compareFloatValue(currentValue, cond.Operator, threshold)
	default:
		return false
	}
}

// compareFloatValue compares a float value against a threshold using the given operator.
func (m *Manager) compareFloatValue(actual float64, operator string, expected float64) bool {
	switch operator {
	case ">", "gt", "greater_than":
		return actual > expected
	case "<", "lt", "less_than":
		return actual < expected
	case ">=", "ge", "greater_equals":
		return actual >= expected
	case "<=", "le", "less_equals":
		return actual <= expected
	case "==", "eq", "equals":
		return actual == expected
	case "!=", "ne", "not_equals":
		return actual != expected
	default:
		return actual > expected
	}
}

// generateAlertID generates a unique alert ID
func generateAlertID() string {
	return "alert_" + core.GenerateID()
}

func generateIncidentID() string {
	return fmt.Sprintf("inc_%d_%s", time.Now().Unix(), generateShortID())
}

func generateShortID() string {
	return fmt.Sprintf("%06x", time.Now().UnixNano()%0xFFFFFF)
}

// GetStats returns alert manager statistics
func (m *Manager) GetStats() core.AlertManagerStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	retryCapacity := 0
	if m.outbox != nil {
		retryCapacity = transitionRetryLimit
	}

	active := 0
	for _, incident := range m.incidents {
		if incident.Status != core.IncidentResolved {
			active++
		}
	}

	return core.AlertManagerStats{
		TotalAlerts:               m.stats.totalAlerts,
		SentAlerts:                m.stats.sentAlerts,
		FailedAlerts:              m.stats.failedAlerts,
		AcknowledgedAlerts:        m.stats.acknowledgedAlerts,
		ResolvedAlerts:            m.stats.resolvedAlerts,
		RateLimitedAlerts:         m.stats.rateLimitedAlerts,
		FilteredAlerts:            m.stats.filteredAlerts,
		QueuePending:              len(m.queue),
		QueueCapacity:             cap(m.queue),
		QueueDropped:              m.queueDropped.Load(),
		OutboxPersistFailed:       m.outboxPersistFailed.Load(),
		OutboxPending:             m.outboxPending.Load(),
		TransitionRetriesPending:  len(m.failedTransitions),
		TransitionRetriesCapacity: retryCapacity,
		TransitionRetriesDropped:  m.transitionRetryDropped.Load(),
		ActiveIncidents:           active,
		LastAlertTime:             m.stats.lastAlertTime,
		VerdictsBySeverity:        m.copyVerdictsBySeverity(),
	}
}

// copyVerdictsBySeverity returns a copy of the verdicts by severity map
func (m *Manager) copyVerdictsBySeverity() map[string]uint64 {
	out := make(map[string]uint64, len(m.stats.verdictsBySeverity))
	for k, v := range m.stats.verdictsBySeverity {
		out[k] = v
	}
	return out
}

// AcknowledgeIncident acknowledges an incident
func (m *Manager) AcknowledgeIncident(incidentID, userID, workspace string) error {
	return m.updateIncident(incidentID, workspace, func(incident *core.Incident, now time.Time) {
		incident.Status = core.IncidentAcked
		incident.AckedAt = &now
		incident.AckedBy = userID
	}, func() { m.stats.acknowledgedAlerts++ })
}

var errAlreadyResolved = &core.ConflictError{Message: "the incident is already resolved"}

// ResolveIncident marks an incident as resolved. One that is resolved already
// keeps its time and who did it.
func (m *Manager) ResolveIncident(incidentID, userID, workspace string) error {
	err := m.updateIncident(incidentID, workspace, func(incident *core.Incident, now time.Time) {
		incident.Status = core.IncidentResolved
		incident.ResolvedAt = &now
		incident.ResolvedBy = userID
	}, func() { m.stats.resolvedAlerts++ })
	if errors.Is(err, errAlreadyResolved) {
		return nil
	}
	return err
}

// DurableIncidentStore is implemented by storage whose SaveIncident may only
// queue the write (the cluster adapter batches automatic incident updates).
// Operator actions use SaveIncidentDurable so a success response means the
// change is stored.
type DurableIncidentStore interface {
	SaveIncidentDurable(incident *core.Incident) error
}

// updateIncident applies an operator change (acknowledge, resolve) to a
// stored incident. The write happens outside m.mu — a replicated write can
// take seconds — and the in-memory incident only changes once it succeeded;
// a failed write is returned instead of being logged and reported as success.
func (m *Manager) updateIncident(incidentID, workspace string, mutate func(*core.Incident, time.Time), onApplied func()) error {
	release := m.lockStandaloneIncidentWrite()
	m.mu.RLock()
	incident, ok := m.incidents[incidentID]
	if !ok {
		m.mu.RUnlock()
		release()
		return &core.NotFoundError{Entity: "incident", ID: incidentID}
	}
	// Fail-closed: require workspace match (never skip when empty). Another
	// workspace's incident is reported as missing, so its ID is not confirmed.
	if workspaceOrDefault(incident.WorkspaceID) != workspaceOrDefault(workspace) {
		m.mu.RUnlock()
		release()
		return &core.NotFoundError{Entity: "incident", ID: incidentID}
	}
	// A page that is not up to date still offers the buttons. Acknowledging a
	// resolved incident opened it again, and the next check announced a second
	// recovery.
	if incident.Status == core.IncidentResolved {
		m.mu.RUnlock()
		release()
		return errAlreadyResolved
	}
	updated := *incident
	updated.Events = append([]core.AlertEvent(nil), incident.Events...)
	updated.Notes = append([]core.IncidentNote(nil), incident.Notes...)
	m.mu.RUnlock()

	mutate(&updated, time.Now())

	if m.storage != nil {
		var err error
		if durable, ok := m.storage.(DurableIncidentStore); ok {
			err = durable.SaveIncidentDurable(&updated)
		} else {
			err = m.storage.SaveIncident(&updated)
		}
		if err != nil {
			release()
			m.logger.Error("Failed to save incident", "incident_id", incidentID, "error", err)
			return fmt.Errorf("save incident: %w", err)
		}
	}

	m.mu.Lock()
	current, ok := m.incidents[incidentID]
	if !ok {
		current = &updated
		m.incidents[incidentID] = current
	} else if incidentStage(current) > incidentStage(&updated) {
		// It was resolved while the acknowledgement was in flight.
		m.mu.Unlock()
		release()
		return errAlreadyResolved
	} else {
		// Keep events appended and stages reached while the write was in
		// flight.
		updated.Events = current.Events
		keepEscalation(&updated, current)
		*current = updated
	}
	onApplied()
	notify := m.incidentNotifier(current)
	m.mu.Unlock()
	release()
	notify()
	return nil
}

// listedIncident returns a copy that stays as it is while the manager goes on
// changing the incident. Its lists are replaced, never written in place.
func listedIncident(incident *core.Incident) *core.Incident {
	listed := *incident
	return &listed
}

// ListActiveIncidents returns incidents that are still open or acknowledged
// (i.e. not yet resolved). Used by alerting/dashboarding callers that
// specifically want the "current incident inbox" view.
func (m *Manager) ListActiveIncidents() []*core.Incident {
	m.mu.RLock()
	defer m.mu.RUnlock()

	incidents := make([]*core.Incident, 0)
	for _, incident := range m.incidents {
		if incident.Status != core.IncidentResolved {
			incidents = append(incidents, listedIncident(incident))
		}
	}
	return incidents
}

// ListIncidents returns every incident the manager knows about — open,
// acknowledged, and resolved. The REST list endpoint uses this so a UI
// can show recovery history; callers that only want active incidents
// can keep using ListActiveIncidents.
func (m *Manager) ListIncidents() []*core.Incident {
	m.mu.RLock()
	defer m.mu.RUnlock()

	incidents := make([]*core.Incident, 0, len(m.incidents))
	for _, incident := range m.incidents {
		incidents = append(incidents, listedIncident(incident))
	}
	return incidents
}

// ListChannelsByWorkspace returns channels filtered by workspace
func (m *Manager) ListChannelsByWorkspace(workspace string) []*core.AlertChannel {
	m.mu.RLock()
	defer m.mu.RUnlock()

	channels := make([]*core.AlertChannel, 0)
	for _, ch := range m.channels {
		if ch.WorkspaceID == "" || ch.WorkspaceID == workspace {
			channels = append(channels, ch)
		}
	}
	// Map order would shuffle the list, and its pages, on every request.
	slices.SortFunc(channels, func(a, b *core.AlertChannel) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return channels
}

// ListChannels returns all registered channels
func (m *Manager) ListChannels() []*core.AlertChannel {
	m.mu.RLock()
	defer m.mu.RUnlock()

	channels := make([]*core.AlertChannel, 0, len(m.channels))
	for _, ch := range m.channels {
		channels = append(channels, ch)
	}
	return channels
}

// ListRulesByWorkspace returns rules filtered by workspace
func (m *Manager) ListRulesByWorkspace(workspace string) []*core.AlertRule {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rules := make([]*core.AlertRule, 0)
	for _, rule := range m.rules {
		if rule.WorkspaceID == "" || rule.WorkspaceID == workspace {
			rules = append(rules, rule)
		}
	}
	slices.SortFunc(rules, func(a, b *core.AlertRule) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return rules
}

// ListRules returns all registered rules
func (m *Manager) ListRules() []*core.AlertRule {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rules := make([]*core.AlertRule, 0, len(m.rules))
	for _, rule := range m.rules {
		rules = append(rules, rule)
	}
	return rules
}

// GetChannel returns a channel by ID
func (m *Manager) GetChannel(id string) (*core.AlertChannel, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ch, ok := m.channels[id]
	if !ok {
		return nil, fmt.Errorf("channel not found: %s", id)
	}
	return ch, nil
}

// GetRule returns a rule by ID
func (m *Manager) GetRule(id string) (*core.AlertRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rule, ok := m.rules[id]
	if !ok {
		return nil, fmt.Errorf("rule not found: %s", id)
	}
	return rule, nil
}

// escalationChecker periodically checks for incidents that need escalation
func (m *Manager) escalationChecker() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.closeDeletedMonitors()
			m.checkEscalations()
			m.forgetExpiredIncidents(time.Now())
		}
	}
}

// forgetExpiredIncidents drops from memory the incidents retention deletes
// from storage.
func (m *Manager) forgetExpiredIncidents(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.incidents, func(_ string, incident *core.Incident) bool { return incident.Expired(now) })
}

// checkEscalations checks all active incidents for escalation
func (m *Manager) checkEscalations() {
	// Resolve each incident's rule while holding the lock. Copying the map reference
	// (rules := m.rules) copies only the header: the reads below would then happen on
	// the live map, which RegisterRule and UnregisterRule write under this same mutex.
	// A rule edit concurrent with an escalation check is a data race on that map and
	// can abort the process with "fatal error: concurrent map read and map write".
	type escalationWork struct {
		incident *core.Incident
		rule     *core.AlertRule
	}

	m.mu.RLock()
	work := make([]escalationWork, 0, len(m.incidents))
	for _, inc := range m.incidents {
		if inc.Status != core.IncidentOpen && inc.Status != core.IncidentAcked {
			continue
		}
		// Every node of a cluster holds every incident; one escalates it.
		if m.retries != nil && !m.retries.owns(inc.SoulID) {
			continue
		}
		rule, ok := m.rules[inc.RuleID]
		if !ok || rule.Escalation == nil || len(rule.Escalation.Stages) == 0 {
			continue
		}
		// Decide under the read lock: shouldEscalate reads incident fields
		// (AckedAt, LastEscalatedAt, EscalationLevel) that updateIncident and
		// escalateIncident write under the write lock. Reading them after
		// RUnlock raced with an acknowledge or escalation.
		if !m.shouldEscalate(inc, rule) {
			continue
		}
		work = append(work, escalationWork{incident: inc, rule: rule})
	}
	m.mu.RUnlock()

	for _, w := range work {
		select {
		case <-m.stopCh:
			return
		default:
		}
		if m.escalationOnHold(w.incident) {
			continue
		}
		m.escalateIncident(w.incident, w.rule)
	}
}

// escalationOnHold reports whether an incident waits with its next stage: no
// alerts are sent for a monitor under maintenance, and a paused one is not
// being checked. The incident stays open and goes on afterwards.
func (m *Manager) escalationOnHold(incident *core.Incident) bool {
	m.mu.RLock()
	id, workspace := incident.SoulID, defaultWorkspace(incident.WorkspaceID)
	m.mu.RUnlock()
	var soul *core.Soul
	if m.monitor != nil {
		soul = m.monitor(workspace, id)
	}
	if soul == nil {
		soul = &core.Soul{ID: id, WorkspaceID: workspace, Enabled: true}
	}
	return !soul.Enabled || m.isSuppressedByMaintenance(soul, time.Now().UTC())
}

// shouldEscalate determines if an incident needs escalation
func (m *Manager) shouldEscalate(incident *core.Incident, rule *core.AlertRule) bool {
	esc := rule.Escalation
	if esc == nil || len(esc.Stages) == 0 {
		return false
	}

	// Check if we have more stages
	if incident.EscalationLevel >= len(esc.Stages) {
		return false
	}

	// Get current stage
	stage := esc.Stages[incident.EscalationLevel]

	// "not_acknowledged" (the default) stops at acknowledgement;
	// "not_resolved" keeps escalating an acknowledged incident until resolved.
	if incident.AckedAt != nil && stage.Condition != "not_resolved" {
		return false
	}

	// Calculate time since last escalation (or since started if never escalated)
	var timeSinceLastEvent time.Duration
	if incident.LastEscalatedAt != nil {
		timeSinceLastEvent = time.Since(*incident.LastEscalatedAt)
	} else {
		timeSinceLastEvent = time.Since(incident.StartedAt)
	}

	// Check wait time for this stage
	wait := stage.Wait.Duration
	if wait == 0 {
		wait = 15 * time.Minute // Default 15 minute escalation timeout
	}

	return timeSinceLastEvent >= wait
}

// workspaceOrDefault maps the empty workspace to "default".
func workspaceOrDefault(workspace string) string {
	if workspace == "" {
		return "default"
	}
	return workspace
}
