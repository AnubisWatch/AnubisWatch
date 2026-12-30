package probe

import "testing"

func TestMalformedSchemaConstraints(t *testing.T) {
	run := func(x string) bool { return validateJSONSchema([]byte(`{"a":1}`), x, false) }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{`{"type":"object"}`, true},
		{`{"type":"typo"}`, false},
		{`{"required":[1]}`, false},
		{`{"properties":{"a":{"enum":"x"}}}`, false},
		{`null`, false},
		{`{"required":"a"}`, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
