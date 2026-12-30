package probe

import "testing"

func TestSRVInvalidPort(t *testing.T) {
	run := func(expected string) bool {
		return dnsRecordMatches("SRV", "srv.example.:443 (priority=1, weight=2)", expected)
	}
	for _, tc := range []struct {
		expected string
		want     bool
	}{
		{"srv.example:443", true},
		{"srv.example:bad", false},
		{"1 2 bad srv.example", false},
		{"srv.example", true},
	} {
		if got := run(tc.expected); got != tc.want {
			t.Errorf("dnsRecordMatches case %+v returned %v", tc, got)
		}
	}
}
