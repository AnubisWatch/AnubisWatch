package agent

import "testing"

func TestInvalidMemoryReading(t *testing.T) {
	run := func(x string) bool { _, err := ParseMeminfo("MemTotal: 10 kB\n" + x); return err == nil }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"MemAvailable: 4 kB", true},
		{"MemAvailable: -1 kB", false},
		{"SwapFree: bad kB", false},
		{"Other: bad", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
