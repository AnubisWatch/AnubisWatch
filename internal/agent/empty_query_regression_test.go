package agent

import (
	"strings"
	"testing"
)

func TestAgentEmptyQuery(t *testing.T) {
	run := func(suffix string) string {
		u, err := PushURL("https://agent.invalid/base"+suffix, testToken)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(u, testToken)
	}
	for _, tc := range []struct {
		suffix string
		want   string
	}{
		{"?x=1", "https://agent.invalid/base/api/v1/agent/"},
		{"?", "https://agent.invalid/base/api/v1/agent/"},
		{"/?#frag", "https://agent.invalid/base/api/v1/agent/"},
		{"/", "https://agent.invalid/base/api/v1/agent/"},
	} {
		if got := run(tc.suffix); got != tc.want {
			t.Errorf("PushURL case %+v returned %v", tc, got)
		}
	}
}
