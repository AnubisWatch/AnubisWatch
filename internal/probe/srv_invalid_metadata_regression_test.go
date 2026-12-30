package probe

import (
	"testing"
)

func TestSRVInvalidMetadata(t *testing.T) {
	run := func(s string) bool { return dnsRecordMatches("SRV", "srv.:80 (priority=10, weight=5)", s) }
	for _, tc := range []struct {
		input string
		want  bool
	}{{"10 5 80 srv", true}, {"bad 5 80 srv", false}, {"10 bad 80 srv", false}, {"srv:80 (priority=10x, weight=5)", false}, {"srv:80", true}, {"srv:80 (priority=bad, weight=5)", false}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
