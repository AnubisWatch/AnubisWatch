package core

import "testing"

func TestAbsentFilterDetail(t *testing.T) {
	run := func(x string) bool {
		e := &AlertEvent{}
		f := AlertFilter{Field: "label", Operator: x, Values: []string{""}}
		if x == "present" {
			f.Operator = "eq"
			e.Details = map[string]string{"label": ""}
		}
		return f.Matches(e)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"present", true},
		{"eq", false},
		{"in", false},
		{"contains", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
