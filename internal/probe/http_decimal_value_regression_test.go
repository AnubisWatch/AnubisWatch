package probe

import "testing"

func TestHttpDecimalValue(t *testing.T) {
	run := func(x string) string { s, _ := extractJSONPathValue([]byte("{\"v\":"+x+"}"), "$.v"); return s }
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"1.0", "1"},
		{"0.10000000000000001", "0.10000000000000001"},
		{"1e-400", "1e-400"},
		{"1e3", "1000"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
