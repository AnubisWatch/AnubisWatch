package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/mail"
	"github.com/AnubisWatch/anubiswatch/internal/statuspage"
)

// newMailQueue builds the outgoing mail queue from the mail: section, or
// returns nil when no relay is configured.
func newMailQueue(cfg *core.Config, logger *slog.Logger) (*mail.Queue, error) {
	if !cfg.Mail.Enabled() {
		return nil, nil
	}
	mailer, err := mail.New(cfg.Mail)
	if err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	logger.Info("outgoing mail enabled",
		"host", cfg.Mail.Host,
		"port", cfg.Mail.EffectivePort(),
		"tls", cfg.Mail.EffectiveTLS(),
		"public_url", cfg.Server.PublicBaseURL())
	return mail.NewQueue(mailer, logger, mail.QueueOptions{}), nil
}

// leaderWait bounds how long a notification waits for a cluster leader.
const leaderWait = 30 * time.Second

// leaderAfterElection reports whether this node is the leader, waiting up to
// wait while the cluster has none. The node that opened an incident may do so
// during an election and then win it: asking it at once would find no leader,
// and nobody would send the email.
func leaderAfterElection(mgr interface {
	HasQuorum() bool
	IsLeader() bool
}, wait time.Duration) bool {
	for deadline := time.Now().Add(wait); !mgr.HasQuorum() && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	return mgr.IsLeader()
}

// incidentHook feeds alert incidents to the live WebSocket stream and, when
// subscriptions are enabled, to status page subscribers.
func incidentHook(live func(*core.Incident), pages *statuspage.Handler) func(*core.Incident) {
	if pages == nil || !pages.SubscriptionsAvailable() {
		return live
	}
	return func(incident *core.Incident) {
		live(incident)
		pages.NotifyIncident(incident)
	}
}
