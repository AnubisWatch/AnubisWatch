package agent

import (
	"testing"
)

func TestUptimeWholeSeconds(t *testing.T) {
	run := func(input string) uint64 {
		v, err := ParseUptime(input)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		input string
		want  uint64
	}{{"42.01", 42}, {"9007199254740993.00", 9007199254740993}, {"18446744073709551615.99", 18446744073709551615}, {"1.99999999999999999", 1}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
