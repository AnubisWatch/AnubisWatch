package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRebuildRegionIdentity(t *testing.T) {
	run := func(mode string) string {
		d := NewDistributor("a", "east", StrategyRoundRobin, newTestLogger())
		d.RegisterNode("a", "east")
		d.RegisterNode("b", "west")
		s := &core.Soul{ID: "s", Regions: []string{"east"}}
		ss := []*core.Soul{s}
		if mode != "single" {
			ss = append(ss, &core.Soul{ID: "s", Regions: []string{"west"}})
		}
		if mode == "free" {
			s.Regions = nil
		}
		if mode == "allowed" {
			d.RegisterNode("b", "east")
		}
		plan := d.Rebuild(ss, []NodeLoad{{NodeID: "a", Region: "east"}})
		if plan["s"] != "a" {
			t.Fatal(plan)
		}
		d.UnregisterNode("a")
		owner, _ := d.GetNodeForSoul("s")
		return owner
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"single", ""},
		{"conflict", ""},
		{"free", "b"},
		{"allowed", "b"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
