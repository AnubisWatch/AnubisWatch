package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestFractionalLatencyThreshold(t *testing.T) {
	run := func(us int) bool {
		kind := "threshold"
		if us < 0 {
			kind = "anomaly"
			us = -us
		}
		return NewManager(nil, newTestLogger()).evaluateCondition("", core.AlertCondition{Type: kind, Metric: "latency_ms", Operator: ">", Value: 10.5}, core.SoulAlive, &core.Judgment{Duration: time.Duration(us) * time.Microsecond})
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{11000, true},
		{10501, true},
		{10500, false},
		{-10501, true},
		{-10500, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
