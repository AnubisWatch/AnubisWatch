package statuspage

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Two alert rules covering one service opened two incidents, and subscribers
// got every email twice.
func TestOneEmailPerOutageHoweverManyRules(t *testing.T) {
	h, _, mailer := newSubscriptionHandler(t)
	confirmedSubscriber(t, h, mailer, "visitor@example.com")
	sent := len(mailer.all())

	step := func(what, id string, status core.IncidentStatus, want int) {
		t.Helper()
		now := time.Now().UTC()
		h.NotifyIncident(&core.Incident{ID: id, SoulID: "soul-1", SoulName: "API", Status: status,
			StartedAt: now, AckedAt: &now, ResolvedAt: &now})
		if want > 0 {
			mailer.waitFor(sent + want)
		}
		time.Sleep(50 * time.Millisecond)
		if got := len(mailer.all()) - sent; got != want {
			t.Fatalf("%s: %d emails, want %d", what, got, want)
		}
		sent += want
	}
	step("first rule fires", "a1", core.IncidentOpen, 1)
	step("second rule fires", "b1", core.IncidentOpen, 0)
	step("one is acknowledged", "a1", core.IncidentAcked, 1)
	step("the other is acknowledged", "b1", core.IncidentAcked, 0)
	step("service recovers", "a1", core.IncidentResolved, 1)
	// b1 stays open: its rule does not resolve by itself.
	step("second outage", "a2", core.IncidentOpen, 1)
	step("leftover of the first outage is closed", "b1", core.IncidentResolved, 0)
	step("second outage ends", "a2", core.IncidentResolved, 1)
}
