package alert

import (
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"testing"
	"time"
)

func TestUptimeThresholdEquality(t *testing.T) {
	run := func(n int) bool {
		end := time.Unix(100, 0)
		var history []*core.Judgment
		for i := 1; i < n; i++ {
			history = append(history, &core.Judgment{SoulID: "s", Timestamp: end, Status: core.SoulDead})
		}
		m := NewManager(&rateHistoryStorage{judgments: history}, newTestLogger())
		return m.percentageCondition(core.AlertCondition{Metric: "uptime_percent", Operator: "<", Value: 0.8}, &core.Judgment{SoulID: "s", Timestamp: end, Status: core.SoulAlive})
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{{100, false}, {125, false}, {126, true}, {124, false}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
