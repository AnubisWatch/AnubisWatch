package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestFailureRateSameTimeDistinctIDs(t *testing.T) {
	at := time.Unix(1700000000, 0)
	current := &core.Judgment{ID: "now", SoulID: "s", Timestamp: at, Status: core.SoulDead}
	store := &rateHistoryStorage{judgments: []*core.Judgment{
		{ID: "other", SoulID: "s", Timestamp: at, Status: core.SoulDead},
		{ID: "ok", SoulID: "s", Timestamp: at, Status: core.SoulAlive},
	}}
	m := NewManager(store, newTestLogger())
	cond := core.AlertCondition{Threshold: 60}
	if !m.failureRateCondition(cond, current) {
		t.Fatal("two distinct failures in three checks should trigger")
	}
	store.judgments[0] = current
	if m.failureRateCondition(cond, current) {
		t.Fatal("persisted failure counted twice")
	}
}
