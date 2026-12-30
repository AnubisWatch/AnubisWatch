package agent

import (
	"testing"
)

func TestUptimeOutOfRange(t *testing.T) {
	for _, s := range []string{"NaN", "+Inf", "18446744073709551616"} {
		if _, err := ParseUptime(s); err == nil {
			t.Errorf("accepted uptime %q", s)
		}
	}
}
