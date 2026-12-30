package raft

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestApplyPollDeadline(t *testing.T) {
	run := func(timeout time.Duration) time.Duration {
		var elapsed time.Duration
		synctest.Test(t, func(t *testing.T) {
			n := &Node{}
			start := time.Now()
			if err := n.WaitForApplied(1, timeout); err == nil {
				t.Fatal("missing timeout")
			}
			elapsed = time.Since(start)
		})
		return elapsed
	}
	for _, tc := range []struct {
		input time.Duration
		want  time.Duration
	}{
		{-1, 0},
		{time.Millisecond, time.Millisecond},
		{0, 0},
		{applyPollInterval, applyPollInterval},
		{7 * time.Millisecond, 7 * time.Millisecond},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
