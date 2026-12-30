package core

import "testing"

func TestPercentageMetricValidation(t *testing.T) {
	run := func(x string) bool {
		return (AlertRule{Conditions: []AlertCondition{{Type: "percentage", Metric: x}}}).ValidateMetrics() == nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"failure_rate", true},
		{"latency", false},
		{"uptime_percent", true},
		{"packet_loss_percent", true},
		{"", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
