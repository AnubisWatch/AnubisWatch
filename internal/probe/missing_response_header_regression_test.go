package probe

import (
	"net/http"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMissingResponseHeader(t *testing.T) {
	run := func(x string) bool {
		h := http.Header{}
		if x != "missing" {
			h.Set("X-Example", x)
		}
		_, ok := NewHTTPChecker().evaluateAssertions(&core.HTTPConfig{ResponseHeaders: map[string]string{"X-Example": ""}}, nil, &http.Response{Header: h}, 0)
		return ok
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"", true},
		{"missing", false},
		{"value", false},
		{" ", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
