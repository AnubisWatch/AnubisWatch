package core

import "testing"

func TestImpossibleCompound(t *testing.T) {
	run := func(x int) bool {
		cond := AlertCondition{Type: "compound", Logic: "at_least", Threshold: 2}
		for i := 0; i < x; i++ {
			cond.SubConditions = append(cond.SubConditions, AlertCondition{Type: "threshold"})
		}
		return (AlertRule{Name: "r", Channels: []string{"c"}, Conditions: []AlertCondition{cond}}).ValidateMetrics() == nil
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{2, true},
		{1, false},
		{0, false},
		{3, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
