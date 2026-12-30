package alert

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestPercentageIntegerValue(t *testing.T) {
	run := func(v any) bool {
		cond := core.AlertCondition{Type: "percentage", Metric: "packet_loss_percent", Operator: ">", Value: v}
		j := &core.Judgment{Details: &core.JudgmentDetails{PacketLoss: 5}}
		return (&Manager{}).percentageCondition(cond, j)
	}
	for _, tc := range []struct {
		value any
		want  bool
	}{
		{float64(10), false},
		{10, false},
		{5, false},
		{4, true},
	} {
		if got := run(tc.value); got != tc.want {
			t.Errorf("percentageCondition case %+v returned %v", tc, got)
		}
	}
}
