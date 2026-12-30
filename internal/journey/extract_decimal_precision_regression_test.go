package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestExtractDecimalPrecision(t *testing.T) {
	run := func(num string) string {
		return (&Executor{}).extractFromBody("{\"v\":"+num+"}", core.ExtractionRule{Path: "$.v"})
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"1e3", "1000"},
		{"1.00000000000000001", "1.00000000000000001"},
		{"1e-400", "1e-400"},
		{"2.5", "2.5"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
