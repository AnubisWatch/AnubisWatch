package journey

import (
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"testing"
)

func TestJSONEqualityPrecision(t *testing.T) {
	run := func(num string) bool {
		j := &core.Judgment{Details: &core.JudgmentDetails{ResponseBody: "{\"v\":" + num + "}"}}
		return (&Executor{}).runAssertion(j, core.Assertion{Type: "json_path", Target: "$.v", Operator: "eq", Expected: "1"}).Passed
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{{"1.0", true}, {"1.00000000000000001", false}, {"0.99999999999999999", false}, {"1e0", true}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
