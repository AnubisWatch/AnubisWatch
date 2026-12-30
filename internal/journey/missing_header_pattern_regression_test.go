package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMissingHeaderPattern(t *testing.T) {
	run := func(mode string) bool {
		headers := map[string]string{}
		if mode == "empty" {
			headers["X-State"] = ""
		}
		a := core.Assertion{Type: "header", Target: "X-State", Operator: "regex", Expected: "^$"}
		switch mode {
		case "contains":
			a.Operator = "contains"
			a.Expected = ""
		case "negative":
			a.Operator = "not_equals"
			a.Expected = "down"
		}
		j := &core.Judgment{Details: &core.JudgmentDetails{ResponseHeaders: headers}}
		return (&Executor{}).runAssertion(j, a).Passed
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"empty", true},
		{"missing", false},
		{"contains", false},
		{"negative", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
