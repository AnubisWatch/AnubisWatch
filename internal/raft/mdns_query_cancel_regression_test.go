package raft

import (
	"testing"
	"testing/synctest"
)

func TestMDNSQueryCancellation(t *testing.T) {
	run := func(periodic, stopFirst bool) bool {
		finished := false
		synctest.Test(t, func(t *testing.T) {
			c := (&Discovery{}).newMDNSClient()
			if stopFirst {
				c.Stop()
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				if periodic {
					c.queryPeriodically()
				} else {
					c.Query("test")
				}
			}()
			synctest.Wait()
			c.Stop()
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
		periodic, stopFirst bool
		want                bool
	}{
		{true, true, true},
		{false, false, true},
		{false, true, true},
		{true, false, true},
	} {
		if got := run(tc.periodic, tc.stopFirst); got != tc.want {
			t.Errorf("Query case %+v returned %v", tc, got)
		}
	}
}
