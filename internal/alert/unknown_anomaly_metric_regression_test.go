package alert

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestUnknownAnomalyMetric(t *testing.T) {
	run := func(x string) bool {
		return (&Manager{}).checkAnomaly(core.AlertCondition{Metric: x, Threshold: 500}, &core.Judgment{Status: core.SoulDead, StatusCode: 503})
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"status_code", true},
		{"cpu", false},
		{"latency", false},
		{"typo", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
