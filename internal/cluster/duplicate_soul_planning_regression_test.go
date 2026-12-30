package cluster

import (
	"reflect"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestDuplicateSoulPlanning(t *testing.T) {
	run := func(n int) bool {
		ss, ms := ownerSetFixture(5, 3)
		var more []*core.Soul
		for i := 0; i < n; i++ {
			more = append(more, ss[0])
		}
		want := PlanOwnerSets(StrategyRoundRobin, ss, ms, 2)
		got := PlanOwnerSets(StrategyRoundRobin, append(more, ss...), ms, 2)
		return reflect.DeepEqual(want, got)
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{0, true},
		{1, true},
		{2, true},
		{4, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
