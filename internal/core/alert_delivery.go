package core

import "time"

// PendingAlertDelivery is one notification awaiting delivery to one channel.
// Destination credentials remain in the channel record, not in the outbox.
type PendingAlertDelivery struct {
	Event     AlertEvent `json:"event"`
	ChannelID string     `json:"channel_id"`
	// ChannelFingerprint fences deliveries when the destination or its
	// configuration changes while a notification is pending.
	ChannelFingerprint string    `json:"channel_fingerprint,omitempty"`
	Attempts           int       `json:"attempts"`
	NextAttempt        time.Time `json:"next_attempt"`
	// FailingSince and LastError describe the destination, not this record:
	// since when it accepts nothing, and why. Zero while no send failed.
	FailingSince time.Time `json:"failing_since,omitzero"`
	LastError    string    `json:"last_error,omitempty"`
	// IncidentID is set on an escalation, which nobody needs any more once the
	// incident is resolved or, unless UntilResolved, acknowledged.
	IncidentID    string `json:"incident_id,omitempty"`
	UntilResolved bool   `json:"until_resolved,omitempty"`
}

// AlertChannelDelivery is what a channel still has to deliver.
type AlertChannelDelivery struct {
	// Pending counts the notifications waiting for this channel.
	Pending int `json:"pending"`
	// FailingSince is when the channel stopped accepting notifications; nil
	// while the last send succeeded.
	FailingSince *time.Time `json:"failing_since,omitempty"`
	// LastError says in a few words why, without the destination's address.
	LastError string `json:"last_error,omitempty"`
}
