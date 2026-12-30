package sla

import "testing"

func TestDeferredBudgetPrecision(t *testing.T) {
	run := func(down float64) bool {
		target := 100.0
		tally := &Tally{DowntimeSeconds: down}
		want := Build(tally, 10, 0, &target)
		got := Build(tally, 10, 0, nil)
		ApplyBudget(&got, &target)
		return got.ErrorBudget.Met == want.ErrorBudget.Met
	}
	for _, tc := range []struct {
		input float64
		want  bool
	}{
		{0.001, true},
		{0.0004, true},
		{0.000001, true},
		{0, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
	target := 100.0
	r := Build(&Tally{DowntimeSeconds: 0.0004}, 10, 0, nil)
	r.DowntimeSeconds = 1
	ApplyBudget(&r, &target)
	if r.ErrorBudget.ConsumedDowntimeSeconds != 1 {
		t.Fatal("edited total ignored")
	}
}
