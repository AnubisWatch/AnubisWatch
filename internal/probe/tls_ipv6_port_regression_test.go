package probe

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestTLSIPv6DefaultPort(t *testing.T) {
	run := func(target string) string {
		s := &core.Soul{Target: target}
		if err := NewTLSChecker().Validate(s); err != nil {
			t.Fatal(err)
		}
		return s.Target
	}
	for _, tc := range []struct {
		target string
		want   string
	}{
		{"8.8.8.8", "8.8.8.8:443"},
		{"2001:4860:4860::8888", "[2001:4860:4860::8888]:443"},
		{"[2001:4860:4860::8888]", "[2001:4860:4860::8888]:443"},
		{"[2001:4860:4860::8888]:8443", "[2001:4860:4860::8888]:8443"},
	} {
		if got := run(tc.target); got != tc.want {
			t.Errorf("Validate case %+v returned %v", tc, got)
		}
	}
}
