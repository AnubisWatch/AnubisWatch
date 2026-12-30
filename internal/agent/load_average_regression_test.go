package agent

import "testing"

func TestInvalidLoadAverage(t *testing.T) {
	run := func(s string) bool { _, _, _, err := ParseLoadavg(s); return err == nil }
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"0 1 2", true},
		{"NaN 1 2", false},
		{"0 +Inf 2", false},
		{"0 1 -1", false},
	} {
		if got := run(tc.s); got != tc.want {
			t.Errorf("ParseLoadavg case %+v returned %v", tc, got)
		}
	}
}
