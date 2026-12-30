package agent

import "testing"

func TestCpuTickSum(t *testing.T) {
	run := func(x string) bool { _, err := ParseCPUStat("cpu " + x); return err == nil }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"1 0 0 1", true},
		{"18446744073709551615 0 0 1", false},
		{"0 0 0 18446744073709551615 1", false},
		{"18446744073709551615 0 0 0 0 0 0 0 1", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
