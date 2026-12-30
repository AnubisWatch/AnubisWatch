package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestUnencodableStoredRecords(t *testing.T) {
	run := func(x string) bool {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		at := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		switch x {
		case "ok":
			return db.SaveJourney(ctx, &core.JourneyConfig{ID: "j"}) == nil
		case "journey":
			return db.SaveJourney(ctx, &core.JourneyConfig{ID: "j", CreatedAt: at}) == nil
		case "incident":
			return db.SaveIncident(&core.Incident{ID: "i", StartedAt: at}) == nil
		case "page":
			return db.SaveStatusPage(&core.StatusPage{ID: "p", CreatedAt: at}) == nil
		case "event":
			return db.SaveAlertEvent(&core.AlertEvent{ID: "e", SoulID: "s", Timestamp: at}) == nil
		case "subscription":
			return db.SaveStatusPageSubscription(&core.StatusPageSubscription{ID: "s", SubscribedAt: at}) == nil
		case "rule":
			return db.SaveRule(ctx, &core.AlertRule{ID: "r", Conditions: []core.AlertCondition{{Value: make(chan int)}}}) == nil
		}
		return db.SaveVerdict(ctx, &core.Verdict{ID: "v", FiredAt: at}) == nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"ok", true},
		{"journey", false},
		{"incident", false},
		{"page", false},
		{"event", false},
		{"subscription", false},
		{"rule", false},
		{"verdict", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
