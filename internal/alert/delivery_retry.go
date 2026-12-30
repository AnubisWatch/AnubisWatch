package alert

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A clustered node writes a notification down before it sends it: the pending
// records and the cooldown entry are committed by a majority in one step. A
// node cut off from the others cannot commit, so it stays silent and leaves the
// news to the node that takes the monitor over; one that dies while sending
// leaves the record behind for that node. A delivered record is deleted, one
// its channel did not accept is retried by whichever node owns the monitor.

// DeliveryRetryStore shares undelivered notifications between cluster nodes.
// Saves and deletes may be applied later; the queue below keeps this node's
// view current meanwhile.
type DeliveryRetryStore interface {
	// CommitPendingDeliveries returns nil only when a majority holds the
	// records and, unless it is nil, the cooldown entry.
	CommitPendingDeliveries(workspace string, cooldown *core.AlertHistoryEntry, items []*core.PendingAlertDelivery) error
	SavePendingDelivery(*core.PendingAlertDelivery) error
	DeletePendingDelivery(workspace, eventID, channelID string) error
	LoadPendingDeliveries() ([]core.PendingAlertDelivery, error)
}

// SetDeliveryRetries makes undelivered notifications shared and retried. owns
// reports whether this node speaks for a monitor or journey. Call it before
// Start, and not together with SetDeliveryOutbox.
func (m *Manager) SetDeliveryRetries(store DeliveryRetryStore, owns func(soulID string) bool) {
	m.retries = &retryQueue{
		store:   store,
		owns:    owns,
		items:   make(map[deliveryKey]core.PendingAlertDelivery),
		mine:    make(map[deliveryKey]bool),
		sending: make(map[soulChannel]int),
	}
	m.outboxReady = make(chan struct{})
}

// pendingDeliveries is what the delivery loop needs of its store: the
// standalone outbox or the cluster's shared retries.
type pendingDeliveries interface {
	ListWorkspaceIDs() []string
	ListPendingAlertDeliveries(string) ([]core.PendingAlertDelivery, error)
	SavePendingAlertDelivery(*core.PendingAlertDelivery) error
	DeletePendingAlertDelivery(string, string, string) error
}

func (m *Manager) pendingStore() pendingDeliveries {
	if m.outbox != nil {
		return m.outbox
	}
	if m.retries != nil {
		return m.retries
	}
	return nil
}

type deliveryKey struct{ workspace, event, channel string }
type soulChannel struct{ workspace, soul, channel string }

type retryQueue struct {
	store DeliveryRetryStore
	owns  func(string) bool

	mu    sync.Mutex
	items map[deliveryKey]core.PendingAlertDelivery
	// mine marks records this node wrote, whose write may still be on its way
	// when the store is read again.
	mine map[deliveryKey]bool
	// sending counts first sends in progress, so a recovery never overtakes the
	// outage it ends.
	sending map[soulChannel]int
}

func recordKey(item *core.PendingAlertDelivery) deliveryKey {
	return deliveryKey{defaultWorkspace(item.Event.WorkspaceID), item.Event.ID, item.ChannelID}
}

func (q *retryQueue) ListWorkspaceIDs() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	seen := make(map[string]bool)
	var ids []string
	for key := range q.items {
		if !seen[key.workspace] {
			seen[key.workspace] = true
			ids = append(ids, key.workspace)
		}
	}
	sort.Strings(ids)
	return ids
}

// ListPendingAlertDeliveries leaves out monitors whose earlier notification is
// being sent right now: its outcome decides what comes next.
func (q *retryQueue) ListPendingAlertDeliveries(workspace string) ([]core.PendingAlertDelivery, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var items []core.PendingAlertDelivery
	for key, item := range q.items {
		if key.workspace == workspace && q.sending[soulChannel{workspace, item.Event.SoulID, item.ChannelID}] == 0 {
			items = append(items, item)
		}
	}
	return items, nil
}

func (q *retryQueue) SavePendingAlertDelivery(item *core.PendingAlertDelivery) error {
	if err := q.store.SavePendingDelivery(item); err != nil {
		return err
	}
	key := recordKey(item)
	q.mu.Lock()
	q.items[key] = *item
	q.mine[key] = true
	q.mu.Unlock()
	return nil
}

// commit stores new records so that they outlive this node.
func (q *retryQueue) commit(workspace string, cooldown *core.AlertHistoryEntry, items []*core.PendingAlertDelivery) error {
	if err := q.store.CommitPendingDeliveries(workspace, cooldown, items); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, item := range items {
		key := recordKey(item)
		q.items[key] = *item
		q.mine[key] = true
	}
	return nil
}

func (q *retryQueue) DeletePendingAlertDelivery(workspace, eventID, channelID string) error {
	if err := q.store.DeletePendingDelivery(workspace, eventID, channelID); err != nil {
		return err
	}
	q.forget(deliveryKey{defaultWorkspace(workspace), eventID, channelID})
	return nil
}

func (q *retryQueue) forget(key deliveryKey) {
	q.mu.Lock()
	delete(q.items, key)
	delete(q.mine, key)
	q.mu.Unlock()
}

// begin claims a first send. It refuses while an earlier notification of the
// same monitor has not reached the channel.
func (q *retryQueue) begin(key soulChannel) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sending[key] > 0 {
		return false
	}
	for id, item := range q.items {
		if id.workspace == key.workspace && id.channel == key.channel && item.Event.SoulID == key.soul {
			return false
		}
	}
	q.sending[key]++
	return true
}

func (q *retryQueue) end(key soulChannel) {
	q.mu.Lock()
	if q.sending[key]--; q.sending[key] <= 0 {
		delete(q.sending, key)
	}
	q.mu.Unlock()
}

// reload replaces the queue with what the store holds, keeping this node's own
// records: theirs may not have been applied yet.
func (q *retryQueue) reload() error {
	stored, err := q.store.LoadPendingDeliveries()
	if err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	items := make(map[deliveryKey]core.PendingAlertDelivery, len(stored))
	for i := range stored {
		items[recordKey(&stored[i])] = stored[i]
	}
	for key := range q.mine {
		if item, ok := q.items[key]; ok {
			items[key] = item
		}
	}
	q.items = items
	return nil
}

// LoadPendingDelivery installs an undelivered notification another node shared.
func (m *Manager) LoadPendingDelivery(item *core.PendingAlertDelivery) {
	if m.retries == nil || item == nil || item.Event.ID == "" || item.ChannelID == "" {
		return
	}
	key := recordKey(item)
	m.retries.mu.Lock()
	m.retries.items[key] = *item
	delete(m.retries.mine, key)
	m.retries.mu.Unlock()
}

// UnloadPendingDelivery forgets a notification another node delivered.
func (m *Manager) UnloadPendingDelivery(workspace, eventID, channelID string) {
	if m.retries != nil {
		m.retries.forget(deliveryKey{defaultWorkspace(workspace), eventID, channelID})
	}
}

// queueRetry keeps a notification for the delivery loop. attempts is how often
// it was sent without success.
func (m *Manager) queueRetry(event *core.AlertEvent, ch *core.AlertChannel, attempts int) bool {
	fingerprint, err := channelFingerprint(ch)
	if err != nil {
		m.logger.Error("Failed to keep notification", "channel", ch.ID, "error", err)
		return false
	}
	item := &core.PendingAlertDelivery{Event: *event, ChannelID: ch.ID, ChannelFingerprint: fingerprint, Attempts: attempts}
	item.Event.WorkspaceID = defaultWorkspace(event.WorkspaceID)
	item.Event.ChannelID, item.Event.ChannelType = "", ""
	if attempts > 0 {
		item.NextAttempt = time.Now().UTC().Add(retryDelay(attempts))
	}
	return m.keepForRetry(item)
}

func (m *Manager) keepForRetry(item *core.PendingAlertDelivery) bool {
	m.stampFailure(item)
	if err := m.retries.SavePendingAlertDelivery(item); err != nil {
		m.logger.Error("Failed to keep notification", "channel", item.ChannelID, "error", err)
		return false
	}
	m.wakeOutbox()
	return true
}

func retryDelay(attempts int) time.Duration { return time.Second << min(attempts, 8) }

// maxChannelWait bounds how long a channel that failed is left alone. It is
// shorter than a record's own longest wait, and always half of it, so a
// message the destination refuses never keeps the others from being tried.
const maxChannelWait = time.Minute

// channelHealth is a channel whose last send failed.
type channelHealth struct {
	fingerprint string
	failures    int
	since       time.Time
	next        time.Time
	reason      string
}

// noteChannelResult records the outcome of a send. Sends that were under way
// together count as one failure.
func (m *Manager) noteChannelResult(ch *core.AlertChannel, err error) {
	key := outboxChannel{defaultWorkspace(ch.WorkspaceID), ch.ID}
	m.outboxMu.Lock()
	defer m.outboxMu.Unlock()
	if err == nil {
		delete(m.channelHealth, key)
		return
	}
	fingerprint, _ := channelFingerprint(ch)
	now := time.Now().UTC()
	health := m.channelHealth[key]
	if health.fingerprint != fingerprint || health.failures == 0 {
		health = channelHealth{fingerprint: fingerprint, since: now}
	} else if now.Before(health.next) {
		return
	}
	health.failures++
	health.next = now.Add(min(time.Second<<min(health.failures-1, 8), maxChannelWait))
	health.reason = deliveryFailureReason(err)
	if m.channelHealth == nil {
		m.channelHealth = make(map[outboxChannel]channelHealth)
	}
	m.channelHealth[key] = health
}

// failingChannel returns what is known about a channel that does not accept
// notifications. A changed channel starts afresh.
func (m *Manager) failingChannel(workspace, channelID, fingerprint string) (channelHealth, bool) {
	m.outboxMu.Lock()
	defer m.outboxMu.Unlock()
	health, ok := m.channelHealth[outboxChannel{defaultWorkspace(workspace), channelID}]
	return health, ok && health.fingerprint == fingerprint
}

// stampFailure writes the state of the destination into a record, so nodes
// that never talked to it can show it.
func (m *Manager) stampFailure(item *core.PendingAlertDelivery) {
	health, failing := m.failingChannel(item.Event.WorkspaceID, item.ChannelID, item.ChannelFingerprint)
	if !failing {
		return
	}
	if item.FailingSince.IsZero() || health.since.Before(item.FailingSince) {
		item.FailingSince = health.since
	}
	item.LastError = health.reason
}

// channelWaits reports whether every send to the item's channel has to wait.
func (m *Manager) channelWaits(item *core.PendingAlertDelivery) bool {
	health, failing := m.failingChannel(item.Event.WorkspaceID, item.ChannelID, item.ChannelFingerprint)
	return failing && time.Now().Before(health.next)
}

// firstSendLease keeps other nodes from sending a record whose first send is
// under way. It is longer than a send may take.
const firstSendLease = 35 * time.Second

// dispatchShared commits a clustered notification for channels and sends it.
func (m *Manager) dispatchShared(event *core.AlertEvent, channels []*core.AlertChannel) {
	workspace := defaultWorkspace(event.WorkspaceID)
	if m.announcedElsewhere(event) {
		m.logger.Info("Another node announced this alert already", "rule", event.RuleID, "soul_id", event.SoulID)
		m.refundRateLimits(channels, event)
		return
	}
	// The alert waited here while this node was cut off or the monitor moved.
	if m.watchLost(event) && m.raisedAgain(event) {
		m.logger.Info("Alert left to the node that took the monitor over", "rule", event.RuleID, "soul_id", event.SoulID)
		m.forgetClaim(event)
		m.refundRateLimits(channels, event)
		return
	}
	items := make([]*core.PendingAlertDelivery, 0, len(channels))
	first := make([]bool, 0, len(channels))
	targets := make([]*core.AlertChannel, 0, len(channels))
	keyOf := func(ch *core.AlertChannel) soulChannel { return soulChannel{workspace, event.SoulID, ch.ID} }
	for _, ch := range channels {
		fingerprint, err := channelFingerprint(ch)
		if err != nil {
			m.logger.Error("Failed to keep notification", "channel", ch.ID, "error", err)
			continue
		}
		item := &core.PendingAlertDelivery{Event: *event, ChannelID: ch.ID, ChannelFingerprint: fingerprint}
		item.Event.WorkspaceID = workspace
		item.Event.ChannelID, item.Event.ChannelType = "", ""
		// A channel that is down, or still owes this monitor's earlier news,
		// leaves the record to the delivery loop.
		_, failing := m.failingChannel(workspace, ch.ID, fingerprint)
		now := !failing && m.retries.begin(keyOf(ch))
		if now {
			item.NextAttempt = time.Now().UTC().Add(firstSendLease)
		}
		m.stampFailure(item)
		items, first, targets = append(items, item), append(first, now), append(targets, ch)
	}
	if err := m.retries.commit(workspace, m.claimedCooldown(event), items); err != nil {
		for i, ch := range targets {
			if first[i] {
				m.retries.end(keyOf(ch))
			}
		}
		m.commitFailed(event, targets, err)
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10)
	for i, ch := range targets {
		if !first[i] {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			defer m.retries.end(keyOf(ch))
			m.firstSend(items[i], ch)
		}()
	}
	wg.Wait()
	m.wakeOutbox()
}

func (m *Manager) firstSend(item *core.PendingAlertDelivery, ch *core.AlertChannel) {
	event := item.Event
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := m.sendToChannel(ctx, &event, ch)
	cancel()
	m.noteChannelResult(ch, err)
	if err != nil {
		m.logger.Error("Failed to send alert; it will be retried", "channel", ch.ID, "soul_id", event.SoulID, "error", err)
		m.stampFailure(item)
		m.deferPending(item, "delivery failed: "+deliveryFailureReason(err))
		return
	}
	if err := m.retries.DeletePendingAlertDelivery(event.WorkspaceID, event.ID, ch.ID); err != nil {
		m.logger.Error("Failed to complete notification", "channel", ch.ID, "error", err)
	}
}

// commitFailed handles a notification no majority took. Whoever watches the
// monitor next finds the same problem and announces it, so an alert its rule
// raises again is dropped; anything told only once is kept for later.
func (m *Manager) commitFailed(event *core.AlertEvent, channels []*core.AlertChannel, err error) {
	if !core.IsRecordTooLarge(err) && m.raisedAgain(event) {
		m.logger.Warn("Alert not sent: the cluster did not confirm it. The next failing check announces it",
			"rule", event.RuleID, "soul_id", event.SoulID, "error", err)
		m.forgetClaim(event)
		m.refundRateLimits(channels, event)
		// The outcome of a write that timed out is unknown.
		for _, ch := range channels {
			if err := m.retries.DeletePendingAlertDelivery(defaultWorkspace(event.WorkspaceID), event.ID, ch.ID); err != nil {
				m.logger.Error("Failed to drop notification", "channel", ch.ID, "error", err)
			}
		}
		return
	}
	m.logger.Warn("The cluster did not confirm a notification; it is sent once it does", "rule", event.RuleID, "soul_id", event.SoulID, "error", err)
	kept := false
	for _, ch := range channels {
		kept = m.queueRetry(event, ch, 0) || kept
	}
	if kept {
		m.persistDedup(event)
	} else {
		m.releaseDedup(event)
	}
}

// raisedAgain reports whether the rule raises the event again while the problem
// lasts. Counts of failures and of time do not matter here: they start over
// when a monitor changes hands, and reach their limit again.
func (m *Manager) raisedAgain(event *core.AlertEvent) bool {
	if event.Kind != "" || event.Judgment == nil || event.Status == core.SoulAlive {
		return false
	}
	m.mu.RLock()
	rule := m.rules[event.RuleID]
	m.mu.RUnlock()
	if rule == nil {
		return false
	}
	if event.SoulType == core.JourneyMonitorType {
		rule = journeyRule(rule)
	}
	for _, cond := range rule.Conditions {
		switch {
		case cond.Type == "consecutive_failures" && event.Status == core.SoulDead,
			cond.Type == "status_for" && (cond.Status == "" || cond.Status == string(event.Status)):
			return true
		}
	}
	return m.checkConditions(rule, event.Status, event.Judgment)
}

// watchLost reports whether this node stopped watching the event's monitor
// since the event, even if it watches it again by now.
func (m *Manager) watchLost(event *core.AlertEvent) bool {
	if !m.retries.owns(event.SoulID) {
		return true
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return event.Timestamp.Before(m.watchedSince[event.SoulID])
}

// announcedElsewhere reports whether another node's cooldown entry replaced the
// one this alert claimed, which happens when this node was cut off in between.
func (m *Manager) announcedElsewhere(event *core.AlertEvent) bool {
	key := dedupKey(event.RuleID, event.SoulID, dedupStatus(event))
	m.history.Mu.Lock()
	defer m.history.Mu.Unlock()
	_, claimed := m.dedupClaims[key]
	return event.Claimed && !claimed && m.history.Entries[key] != nil
}

// claimedCooldown returns a copy of the cooldown entry event claimed, or nil.
func (m *Manager) claimedCooldown(event *core.AlertEvent) *core.AlertHistoryEntry {
	key := dedupKey(event.RuleID, event.SoulID, dedupStatus(event))
	m.history.Mu.Lock()
	defer m.history.Mu.Unlock()
	entry := m.history.Entries[key]
	if entry == nil || m.dedupClaims[key] != event.ID {
		return nil
	}
	snapshot := *entry
	return &snapshot
}

// forgetClaim drops the cooldown entry of an alert that was not sent, on this
// node only: the others never saw it, and a shared release could remove the
// entry of the node that announced the problem instead.
func (m *Manager) forgetClaim(event *core.AlertEvent) {
	key := dedupKey(event.RuleID, event.SoulID, dedupStatus(event))
	m.history.Mu.Lock()
	defer m.history.Mu.Unlock()
	if m.dedupClaims[key] == event.ID {
		delete(m.dedupClaims, key)
		delete(m.history.Entries, key)
	}
}

func (m *Manager) refundRateLimits(channels []*core.AlertChannel, event *core.AlertEvent) {
	for _, ch := range channels {
		m.refundRateLimit(ch, event)
	}
}

// releaseUndelivered lets the next check announce a state nobody was told
// about, when its notification had to be dropped.
func (m *Manager) releaseUndelivered(event *core.AlertEvent) {
	if event.RuleID == "" {
		return
	}
	key := dedupKey(event.RuleID, event.SoulID, dedupStatus(event))
	m.dedupMu.Lock()
	defer m.dedupMu.Unlock()
	m.history.Mu.Lock()
	delete(m.dedupClaims, key)
	delete(m.history.Entries, key)
	m.history.Mu.Unlock()
	if store, ok := m.storage.(DedupStateStore); ok {
		if err := store.DeleteDedupState(defaultWorkspace(event.WorkspaceID), key); err != nil {
			m.logger.Warn("Failed to share released dedup state", "key", key, "error", err)
		}
	}
}

// ChannelDeliveries returns, by channel ID, what the channels of a workspace
// still have to deliver. Channels with nothing pending are left out.
func (m *Manager) ChannelDeliveries(workspace string) map[string]core.AlertChannelDelivery {
	store := m.pendingStore()
	if store == nil {
		return nil
	}
	workspace = defaultWorkspace(workspace)
	items, err := store.ListPendingAlertDeliveries(workspace)
	if err != nil {
		m.logger.Warn("Failed to read pending notifications", "workspace", workspace, "error", err)
		return nil
	}
	out := make(map[string]core.AlertChannelDelivery)
	newest := make(map[string]time.Time)
	for i := range items {
		item := &items[i]
		// Records of an earlier configuration say nothing about this one.
		if m.channelChanged(item) {
			continue
		}
		state := out[item.ChannelID]
		state.Pending++
		if since := item.FailingSince; !since.IsZero() {
			if state.FailingSince == nil || since.Before(*state.FailingSince) {
				state.FailingSince = &since
			}
			if state.LastError == "" || item.Event.Timestamp.After(newest[item.ChannelID]) {
				state.LastError, newest[item.ChannelID] = item.LastError, item.Event.Timestamp
			}
		}
		out[item.ChannelID] = state
	}
	return out
}

// requestError is a transport failure whose text is safe to log. reason keeps
// what the redacted text no longer lets errors.As find.
type requestError struct{ text, reason string }

func (e *requestError) Error() string { return e.text }

// deliveryFailureReason names a failure in a few words that any member may
// see: no address, no path, nothing the destination answered.
func deliveryFailureReason(err error) string {
	var request *requestError
	var netErr net.Error
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var authorityErr x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	switch {
	case errors.As(err, &request):
		return request.reason
	case errors.As(err, &dnsErr) || strings.Contains(err.Error(), "cannot resolve hostname"):
		return "address not found"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "no answer in time"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &certErr), errors.As(err, &authorityErr), errors.As(err, &hostErr):
		return "certificate not accepted"
	case strings.Contains(err.Error(), "SSRF"), strings.Contains(err.Error(), "blocked"):
		return "address not allowed by the security settings"
	}
	if _, status, ok := strings.Cut(err.Error(), "unexpected status: "); ok && len(status) == 3 {
		return "answered with HTTP " + status
	}
	return "sending failed"
}
