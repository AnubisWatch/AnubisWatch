package journey

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestResponseTimePrecision(t *testing.T) {
	run := func(us int) bool {
		return (&Executor{}).runAssertion(&core.Judgment{Duration: time.Duration(us) * time.Microsecond}, core.Assertion{Type: "response_time", Operator: "<=", Expected: "10.5"}).Passed
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{11000, false},
		{10501, false},
		{10500, true},
		{10499, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
