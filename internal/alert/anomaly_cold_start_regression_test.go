package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAnomalyColdStart(t *testing.T) {
	run := func(x int) bool {
		return (&Manager{}).checkAnomaly(core.AlertCondition{Threshold: x}, &core.Judgment{Duration: time.Millisecond * 50})
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{100, false},
		{0, false},
		{49, true},
		{50, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
