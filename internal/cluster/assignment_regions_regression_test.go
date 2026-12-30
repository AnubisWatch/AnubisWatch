package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAssignmentRegionRestriction(t *testing.T) {
	run := func(strategy DistributionStrategy, regions []string) bool {
		d := NewDistributor("n", "east", strategy, newTestLogger())
		d.RegisterNode("n", "east")
		id, err := d.AssignSoul(&core.Soul{ID: "s", Regions: regions})
		_, assigned := d.GetNodeForSoul("s")
		if assigned != (err == nil) || assigned != (id != "") {
			t.Fatal("inconsistent assignment")
		}
		return assigned
	}
	for _, tc := range []struct {
		strategy DistributionStrategy
		regions  []string
		want     bool
	}{
		{StrategyRoundRobin, []string{"east"}, true},
		{StrategyRoundRobin, []string{"west"}, false},
		{StrategyRegionAware, []string{"west"}, false},
		{StrategyHashBased, nil, true},
		{StrategyLoadBased, []string{"north", "east"}, true},
	} {
		if got := run(tc.strategy, tc.regions); got != tc.want {
			t.Errorf("selectNodeForSoul case %+v returned %v", tc, got)
		}
	}
}
