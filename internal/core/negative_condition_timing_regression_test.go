package core

import (
	"testing"
	"time"
)

func TestNegativeConditionTiming(t *testing.T) {
	run := func(x int) bool {
		c := AlertCondition{Type: "status_for", Status: "dead", Duration: Duration{Duration: time.Duration(x) * time.Second}}
		if x < -1 {
			c = AlertCondition{Type: "failure_rate", Window: Duration{Duration: -time.Minute}}
		}
		return (AlertRule{Name: "r", Channels: []string{"c"}, Conditions: []AlertCondition{c}}).ValidateMetrics() == nil
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, true},
		{-1, false},
		{-2, false},
		{0, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
