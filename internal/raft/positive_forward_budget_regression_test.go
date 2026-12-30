package raft

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testPositiveForwardBudgetSource struct {
	Transport
	ms int64
}

func (f *testPositiveForwardBudgetSource) SendForward(_ context.Context, _ string, r *core.ForwardRequest, _ time.Duration) (*core.ForwardResponse, error) {
	f.ms = r.TimeoutMs
	return &core.ForwardResponse{}, nil
}

func TestPositiveForwardBudget(t *testing.T) {
	run := func(us int) int64 {
		var got int64
		synctest.Test(t, func(t *testing.T) {
			ft := &testPositiveForwardBudgetSource{}
			n := &Node{nodeID: "f", leaderID: "l", transport: ft}
			n.state.Store(core.StateFollower)
			if _, err := n.sendForward(core.ForwardRequest{}, time.Duration(us)*time.Microsecond); err != nil {
				t.Fatal(err)
			}
			got = ft.ms
		})
		return got
	}
	for _, tc := range []struct {
		input int
		want  int64
	}{
		{2000, 2},
		{500, 1},
		{1, 1},
		{1000, 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
