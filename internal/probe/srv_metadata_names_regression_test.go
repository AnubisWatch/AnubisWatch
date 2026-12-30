package probe

import "testing"

func TestSrvMetadataNames(t *testing.T) {
	run := func(x string) bool { return dnsRecordMatches("SRV", "srv.:80 (priority=10, weight=5)", x) }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"srv:80 (weight=5)", true},
		{"srv:80 (weigt=9)", false},
		{"srv:80 (weight=5, weight=1)", false},
		{"srv:80 (priority=10)", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
