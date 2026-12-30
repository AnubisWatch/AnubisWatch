package agent

import "testing"

func TestMemoryByteOverflow(t *testing.T) {
	run := func(kb string) bool {
		_, err := ParseMeminfo("MemTotal: " + kb + " kB\nMemAvailable: 1 kB\n")
		return err != nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"1024", false},
		{"18014398509481985", true},
		{"18014398509481983", false},
		{"18014398509481984", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
