package probe

import "testing"

func TestSchemaIntegralNumbers(t *testing.T) {
	run := func(x string) bool { return validateJSONSchema([]byte(x), `{"type":"integer"}`, false) }
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"12", true},
		{"9223372036854775808", true},
		{"1.00000000000000001", false},
		{"1e-400", false},
		{"1.2e1", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
