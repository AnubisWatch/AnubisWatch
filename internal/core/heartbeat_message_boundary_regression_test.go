package core

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestHeartbeatMessageBoundary(t *testing.T) {
	run := func(x string) bool {
		var st HeartbeatState
		st.Apply(HeartbeatFail, time.Unix(1, 0), strings.Repeat("x", MaxHeartbeatMessage-1)+x, "", "")
		return utf8.ValidString(st.LastMessage) && len(st.LastMessage) <= MaxHeartbeatMessage
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"a", true},
		{"é", true},
		{"🕐", true},
		{"日", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
