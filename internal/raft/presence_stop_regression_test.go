package raft

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestPresenceStop(t *testing.T) {
	run := func(mode string) bool {
		var finished bool
		synctest.Test(t, func(t *testing.T) {
			s := &MDNSServer{}
			if mode == "before" {
				s.Stop()
			}
			done := make(chan struct{})
			go func() { defer close(done); s.broadcastPresence() }()
			synctest.Wait()
			if mode == "later" {
				time.Sleep(11 * time.Second)
				synctest.Wait()
			}
			s.Stop()
			if mode == "twice" {
				s.Stop()
			}
			synctest.Wait()
			select {
			case <-done:
				finished = true
			default:
			}
			<-done
		})
		return finished
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"before", true},
		{"during", true},
		{"twice", true},
		{"later", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
