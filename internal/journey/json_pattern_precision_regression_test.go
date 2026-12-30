package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestJsonPatternPrecision(t *testing.T) {
	run := func(x string) bool {
		return (&Executor{}).runAssertion(&core.Judgment{Details: &core.JudgmentDetails{ResponseBody: `{"v":0.10000000000000001}`}}, core.Assertion{Type: "json_path", Target: "$.v", Operator: x, Expected: "0.10000000000000001"}).Passed
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"equals", true},
		{"contains", true},
		{"regex", true},
		{"not_equals", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
