package probe

import "testing"

func TestSchemaExactEnum(t *testing.T) {
	run := func(x string) bool {
		return validateJSONSchema([]byte(x), `{"enum":[9007199254740992,{"n":[1]}]}`, false)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"9007199254740992", true},
		{"9007199254740993", false},
		{`{"n":[1.0]}`, true},
		{`{"n":[1.00000000000000001]}`, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
