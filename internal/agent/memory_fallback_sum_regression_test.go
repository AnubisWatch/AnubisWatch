package agent

import "testing"

func TestMemoryFallbackSum(t *testing.T) {
	run := func(extra string) uint64 {
		m, err := ParseMeminfo("MemTotal: 1024 kB\nMemFree: 1 kB\n" + extra)
		if err != nil {
			t.Fatal(err)
		}
		return m.Used
	}
	for _, tc := range []struct {
		input string
		want  uint64
	}{
		{"Cached: 1023 kB", 0},
		{"Cached: 18014398509481983 kB", 0},
		{"Buffers: 18014398509481983 kB", 0},
		{"Cached: 23 kB", 1024000},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
