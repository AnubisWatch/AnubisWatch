package cluster

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRegionAwarePreference(t *testing.T) {
	run := func(region string) string {
		d := NewDistributor("local", "east", StrategyRegionAware, newTestLogger())
		d.RegisterNode("local", "east")
		d.RegisterNode("remote", "west")
		id, err := d.AssignSoul(&core.Soul{ID: "s", Region: region})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, tc := range []struct {
		region string
		want   string
	}{
		{"", "local"},
		{"west", "remote"},
		{"east", "local"},
		{"missing", "local"},
	} {
		if got := run(tc.region); got != tc.want {
			t.Errorf("selectRegionAware case %+v returned %v", tc, got)
		}
	}
}
