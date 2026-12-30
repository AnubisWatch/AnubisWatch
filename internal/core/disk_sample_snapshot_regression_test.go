package core

import (
	"testing"
	"time"
)

func TestDiskSampleSnapshot(t *testing.T) {
	run := func(x int) uint64 {
		sample := AgentSample{Disks: []AgentDisk{{Mount: "/", Used: 17, Total: 100}}}
		var state AgentState
		state.Apply(AgentConfig{}, sample, time.Unix(1, 0))
		sample.Disks[0].Used = uint64(x)
		return state.Sample.Disks[0].Used
	}
	for _, tc := range []struct {
		input int
		want  uint64
	}{
		{17, 17},
		{21, 17},
		{0, 17},
		{100, 17},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
