# ADR-005: Alert Deduplication Strategy

## Status

Accepted

## Context

Alert systems face the problem of notification flooding:
- A failing service triggers checks every 30-60 seconds
- Each failure generates an alert
- Without deduplication, operators receive hundreds of identical alerts
- Alert fatigue causes important notifications to be ignored

## Decision

We implemented **multi-layer deduplication** with configurable windows.

### Current implementation (2026-11 review)

The manager shares deduplication and rate-limit state in cluster mode.
Standalone mode persists eligible rule, recovery and flapping notifications in a per-channel outbox;
deduplication itself remains in memory. Cluster mode uses a bounded in-memory
queue that can drop events on overflow, and replicates notifications a channel
did not accept for retry by the monitor's owner. Delivery is not guaranteed exactly once. See
`internal/alert/manager.go`, `internal/alert/replication.go` and the
[architecture review](../ARCHITECTURE_REVIEW.md#data-and-consistency-contracts).
The following original design sketch is illustrative; consult the code for the
current keys, timing and behavior.

### Deduplication Layers

1. **Rule-Level Deduplication**:
   - Key: `{rule_id}:{soul_id}:{status}`
   - Window: rule-configured deduplication period
   - Prevents same rule firing for same soul/status repeatedly

2. **Channel-Level Rate Limiting**:
   - Key: `{channel_id}:{soul_id}:{grouping_key}`
   - Window and limit depend on channel configuration
   - Prevents notification channel flooding

3. **Status Change Bypass**:
   - Status changes can produce distinct notifications
   - Delivery remains subject to routing, queue capacity and provider failures

### Implementation

```go
func (m *Manager) isDuplicate(rule *AlertRule, event *AlertEvent) bool {
    key := fmt.Sprintf("dedup:%s:%s:%s", rule.ID, event.SoulID, event.Status)
    
    entry, exists := history.Entries[key]
    if !exists {
        return false // First alert, allow through
    }
    
    // Check if window expired
    if time.Since(entry.LastSent) >= dedupWindow {
        return false // Window expired, allow through
    }
    
    // Status changed? Allow through
    if entry.SoulStatus != event.Status {
        return false
    }
    
    return true // Duplicate within window
}
```

## Consequences

### Positive
- Prevents alert storms
- Configurable per channel
- Recovery notification attempts can still fail or be dropped
- Grouping key allows flexible dedup (by soul, by severity, etc.)

### Negative
- State must be tracked in memory
- Persisting and replicating dedup state adds consistency and recovery complexity
- Complexity in testing edge cases

## Alternatives Considered

### Time-Based Suppression Only
- **Pros**: Simpler implementation
- **Cons**: No per-channel control, rigid
- **Rejected**: Flexibility requirement

### External Rate Limiter (Redis)
- **Pros**: Distributed, persistent
- **Cons**: External dependency, overkill
- **Rejected**: Embedded requirement

### No Deduplication
- **Pros**: Simplest, guarantees delivery
- **Cons**: Alert fatigue, notification storms
- **Rejected**: Operator experience requirement
