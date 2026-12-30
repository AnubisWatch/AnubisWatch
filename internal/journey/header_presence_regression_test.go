package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestHeaderPresence(t *testing.T) {
	run := func(key, op, expected string) bool {
		j := &core.Judgment{Details: &core.JudgmentDetails{ResponseHeaders: map[string]string{"X-Empty": ""}}}
		return (&Executor{}).runAssertion(j, core.Assertion{Type: "header", Target: key, Operator: op, Expected: expected}).Passed
	}
	for _, tc := range []struct {
		key, op, expected string
		want              bool
	}{
		{"X-Empty", "eq", "", true},
		{"missing", "eq", "", false},
		{"missing", "ne", "v", true},
		{"missing", "equals", "", false},
		{"missing", "==", "", false},
		{"x-empty", "eq", "", true},
	} {
		if got := run(tc.key, tc.op, tc.expected); got != tc.want {
			t.Errorf("runAssertion case %+v returned %v", tc, got)
		}
	}
}
