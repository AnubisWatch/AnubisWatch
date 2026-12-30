package probe

import "testing"

func TestEquivalentIpv6Answer(t *testing.T) {
	run := func(x string) bool { return dnsRecordMatches("AAAA", "2001:db8::1", x) }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"2001:db8::1", true},
		{"2001:0DB8:0:0:0:0:0:1", true},
		{"2001:db8::2", false},
		{"2001:DB8::1", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
