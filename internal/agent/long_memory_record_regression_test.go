package agent

import (
	"strings"
	"testing"
)

func TestLongMemoryRecord(t *testing.T) {
	run := func(x int) uint64 {
		m, err := ParseMeminfo("MemTotal: 10 kB\nOther: " + strings.Repeat("x", x) + "\nMemAvailable: 8 kB")
		if err != nil {
			t.Fatal(err)
		}
		return m.Used
	}
	for _, tc := range []struct {
		input int
		want  uint64
	}{
		{1, 2048},
		{70000, 2048},
		{65536, 2048},
		{100000, 2048},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
