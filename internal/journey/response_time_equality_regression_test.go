package journey

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestResponseTimeEquality(t *testing.T) {
	run := func(x int) bool {
		return (&Executor{}).runAssertion(&core.Judgment{Duration: time.Duration(x) * time.Microsecond}, core.Assertion{Type: "response_time", Operator: "equals", Expected: "10"}).Passed
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{10000, true},
		{10500, false},
		{10001, false},
		{9999, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
