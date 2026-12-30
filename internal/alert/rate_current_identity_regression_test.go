package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRateCurrentIdentity(t *testing.T) {
	run := func(n int) bool {
		at := time.Unix(1000, 0)
		j := &core.Judgment{ID: "now", SoulID: "s", Timestamp: at, Status: core.SoulDead}
		store := &rateHistoryStorage{judgments: []*core.Judgment{{ID: "ok", SoulID: "s", Timestamp: at, Status: core.SoulAlive}}}
		for i := 0; i < n; i++ {
			store.judgments = append(store.judgments, j)
		}
		m := NewManager(store, newTestLogger())
		return m.failureRateCondition(core.AlertCondition{Threshold: 60}, j)
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, false},
		{2, false},
		{0, false},
		{3, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
