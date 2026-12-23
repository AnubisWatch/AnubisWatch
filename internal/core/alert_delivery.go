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
}
