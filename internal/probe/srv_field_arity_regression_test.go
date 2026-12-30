package probe

import "testing"

func TestSrvFieldArity(t *testing.T) {
	run := func(x string) bool { return dnsRecordMatches("SRV", "srv.:80 (priority=10, weight=5)", x) }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"10 5 80 srv", true},
		{"10 5 80 bogus srv", false},
		{"10 5 80 1 2 srv", false},
		{"srv:80", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
