package probe

import "testing"

func TestJsonPathEmptySegment(t *testing.T) {
	run := func(x string) bool { _, ok := extractJSONPathValue([]byte(`{"a":{"b":1}}`), x); return ok }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"$.a.b", true},
		{"$.a..b", false},
		{"$.a.", false},
		{"a.b", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
