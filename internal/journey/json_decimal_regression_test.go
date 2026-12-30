package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestJSONDecimalComparison(t *testing.T) {
	run := func(number, operator, expected string) bool {
		j := &core.Judgment{Details: &core.JudgmentDetails{ResponseBody: `{"v":` + number + `}`}}
		return (&Executor{}).runAssertion(j, core.Assertion{Type: "json_path", Target: "$.v", Operator: operator, Expected: expected}).Passed
	}
	for _, tc := range []struct {
		number, operator, expected string
		want                       bool
	}{
		{"0.11", ">", "0.1", true},
		{"0.10000000000000001", ">", "0.1", true},
		{"1e-400", ">", "0", true},
		{"9007199254740993.0", "<=", "9007199254740992", false},
		{"1e3", "eq", "1000", true},
	} {
		if got := run(tc.number, tc.operator, tc.expected); got != tc.want {
			t.Errorf("lookupJSONPath case %+v returned %v", tc, got)
		}
	}
}
