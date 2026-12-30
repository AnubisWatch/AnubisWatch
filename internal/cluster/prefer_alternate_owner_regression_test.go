package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestPreferAlternateOwner(t *testing.T) {
	run := func(mode string) bool {
		d := NewDistributor("a", "east", StrategyHashBased, newTestLogger())
		d.RegisterNode("a", "east")
		d.RegisterNode("b", "east")
		s := &core.Soul{ID: "s", Regions: []string{"east"}}
		old, err := d.AssignSoul(s)
		if err != nil {
			t.Fatal(err)
		}
		other := "a"
		if old == "a" {
			other = "b"
		}
		switch mode {
		case "offline":
			d.nodeLoads[old].Healthy = false
		case "alone":
			d.UnregisterNode(other)
		case "restricted":
			d.RegisterNode(other, "west")
		}
		if err := d.ReassignSoul("s"); err != nil {
			t.Fatal(err)
		}
		owner, ok := d.GetNodeForSoul("s")
		if !ok || d.GetLoadDistribution()[owner].SoulCount != 1 {
			t.Fatal(owner)
		}
		return owner != old
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"offline", true},
		{"both", true},
		{"alone", false},
		{"restricted", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
