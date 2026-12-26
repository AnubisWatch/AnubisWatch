package probe

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestWebSocketCheckerIPv6DefaultPort(t *testing.T) {
	prev := DefaultValidator.Load()
	t.Cleanup(func() { DefaultValidator.Store(prev) })
	t.Setenv("ANUBIS_SSRF_ALLOW_PRIVATE", "1")
	ResetDefaultForTest()

	c := NewWebSocketChecker()
	for _, target := range []string{"ws://[::1]/ws", "wss://[::1]/ws"} {
		j, err := c.Judge(context.Background(), &core.Soul{
			ID:      "ws-ipv6",
			Name:    "IPv6 WS",
			Type:    core.CheckWebSocket,
			Target:  target,
			Timeout: core.Duration{Duration: 200 * time.Millisecond},
		})
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", target, err)
		}
		if strings.Contains(j.Message, "cannot resolve hostname") || strings.Contains(j.Message, "missing port") {
			t.Fatalf("%s: failed to normalize IPv6 host:port: %q", target, j.Message)
		}
	}
}
