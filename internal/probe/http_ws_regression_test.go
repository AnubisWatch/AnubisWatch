package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestHTTPCheckerCachedTransportHonorsSSRFPolicyChanges(t *testing.T) {
	prev := DefaultValidator.Load()
	t.Cleanup(func() { DefaultValidator.Store(prev) })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("ANUBIS_SSRF_ALLOW_PRIVATE", "")
	if err := ConfigureDefaultValidator(true, nil); err != nil {
		t.Fatal(err)
	}

	checker := NewHTTPChecker()
	soul := &core.Soul{
		ID:      "ssrf-cached",
		Name:    "Loopback",
		Type:    core.CheckHTTP,
		Target:  srv.URL,
		Timeout: core.Duration{Duration: 2 * time.Second},
		HTTP:    &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}},
	}

	j1, err := checker.Judge(context.Background(), soul)
	if err != nil || j1.Status != core.SoulAlive {
		t.Fatalf("warm-up Judge = %v, %v (%s), want alive", j1.Status, err, j1.Message)
	}

	if err := ConfigureDefaultValidator(false, nil); err != nil {
		t.Fatal(err)
	}
	j2, err := checker.Judge(context.Background(), soul)
	if err != nil || j2.Status != core.SoulDead {
		t.Fatalf("post-tighten Judge = %v, %v (%s), want dead", j2.Status, err, j2.Message)
	}

	if err := ConfigureDefaultValidator(false, []string{"127.0.0.1/32"}); err != nil {
		t.Fatal(err)
	}
	j3, err := checker.Judge(context.Background(), soul)
	if err != nil || j3.Status != core.SoulAlive {
		t.Fatalf("CIDR-allowed Judge = %v, %v (%s), want alive", j3.Status, err, j3.Message)
	}
}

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
