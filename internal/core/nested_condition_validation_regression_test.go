package core

import "testing"

func TestNestedConditionValidation(t *testing.T) {
	run := func(x string) bool {
		sub := AlertCondition{Type: x}
		if x == "negative" {
			sub.Type = "threshold"
			sub.Threshold = -1
		}
		r := AlertRule{Name: "r", Channels: []string{"c"}, Conditions: []AlertCondition{{Type: "compound", SubConditions: []AlertCondition{{Type: "compound", SubConditions: []AlertCondition{sub}}}}}}
		return r.ValidateMetrics() == nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"threshold", true},
		{"degraded", true},
		{"recovery", true},
		{"bogus", false},
		{"negative", false},
		{"", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
