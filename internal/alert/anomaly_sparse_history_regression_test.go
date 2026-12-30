package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAnomalySparseHistory(t *testing.T) {
	run := func(count, ms int) bool {
		store := &mockAlertStorage{}
		for i := 0; i < count; i++ {
			store.events = append(store.events, &core.AlertEvent{SoulID: "s"})
		}
		cond := core.AlertCondition{Type: "anomaly", Metric: "latency", Threshold: 100, Operator: ">"}
		return NewManager(store, newTestLogger()).checkAnomaly(cond, &core.Judgment{SoulID: "s", Duration: time.Duration(ms) * time.Millisecond})
	}
	for _, tc := range []struct {
		count, ms int
		want      bool
	}{
		{2, 200, true},
		{3, 200, true},
		{3, 100, false},
		{5, 101, true},
	} {
		if got := run(tc.count, tc.ms); got != tc.want {
			t.Errorf("checkAnomaly case %+v returned %v", tc, got)
		}
	}
}
