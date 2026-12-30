package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestUnassignAfterZeroLoadReport(t *testing.T) {
	d := NewDistributor("n", "r", StrategyRoundRobin, newTestLogger())
	d.RegisterNode("n", "r")
	if _, err := d.AssignSoul(&core.Soul{ID: "s"}); err != nil {
		t.Fatal(err)
	}
	d.UpdateNodeLoad("n", 0, 0, 0)
	d.UnassignSoul("s")
	if got := d.GetLoadDistribution()["n"].SoulCount; got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
}
