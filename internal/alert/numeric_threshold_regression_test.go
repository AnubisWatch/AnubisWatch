package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestNumericThresholdValue(t *testing.T) {
	run := func(kind string, value any) bool {
		c := core.AlertCondition{Type: kind, Value: value, Operator: ">", Metric: "latency"}
		return (&Manager{}).evaluateCondition("", c, core.SoulAlive, &core.Judgment{Duration: 50 * time.Millisecond})
	}
	for _, tc := range []struct {
		kind  string
		value any
		want  bool
	}{
		{"threshold", float64(100), false},
		{"threshold", 100, false},
		{"anomaly", 100, false},
		{"anomaly", 40, true},
		{"threshold", 50, false},
	} {
		if got := run(tc.kind, tc.value); got != tc.want {
			t.Errorf("evaluateConditionForRule case %+v returned %v", tc, got)
		}
	}
}
