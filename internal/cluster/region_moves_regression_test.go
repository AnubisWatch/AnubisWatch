package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRegionRestrictedMoves(t *testing.T) {
	run := func(mode, region string) int {
		d := NewDistributor("a", "east", StrategyRoundRobin, newTestLogger())
		d.RegisterNode("a", "east")
		souls := []*core.Soul{{ID: "s", Regions: []string{"east"}}, {ID: "t", Regions: []string{"east"}}}
		if mode == "rebuild" {
			d.Rebuild(souls, []NodeLoad{{NodeID: "a", Region: "east"}})
		} else {
			for _, s := range souls {
				if _, err := d.AssignSoul(s); err != nil {
					t.Fatal(err)
				}
			}
		}
		d.RegisterNode("b", region)
		if mode == "balance" {
			d.checkAndRebalance()
		} else {
			d.UnregisterNode("a")
		}
		return len(d.GetSoulsForNode("b"))
	}
	for _, tc := range []struct {
		mode, region string
		want         int
	}{
		{"leave", "east", 2},
		{"leave", "west", 0},
		{"rebuild", "west", 0},
		{"balance", "west", 0},
		{"balance", "east", 1},
		{"rebuild", "east", 2},
	} {
		if got := run(tc.mode, tc.region); got != tc.want {
			t.Errorf("ReassignSoul case %+v returned %v", tc, got)
		}
	}
}
