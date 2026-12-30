package main

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A node busy with a snapshot applies a committed notification late. It
// counted as not committed, was written down again and sent twice.
func TestCommittedNotificationIsNotKeptTwice(t *testing.T) {
	timeout := &core.RaftError{Code: core.ErrTimeout, Message: "timeout waiting for index 7 to apply locally"}
	lost := &core.RaftError{Code: core.ErrLeadershipLost, Message: "replaced"}
	for name, tt := range map[string]struct {
		index  uint64
		err    error
		failed bool
	}{
		"applied":                {7, nil, false},
		"committed, not applied": {7, timeout, false},
		"never committed":        {0, timeout, true},
		"replaced":               {7, lost, true},
	} {
		if err := commitOutcome(tt.index, tt.err); (err != nil) != tt.failed {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
