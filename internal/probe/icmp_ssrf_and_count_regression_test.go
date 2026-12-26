package probe

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestICMPBlocksUnspecifiedIPAndHandlesNegativeCount(t *testing.T) {
	c := NewICMPChecker()

	j, err := c.Judge(context.Background(), &core.Soul{
		ID:     "icmp-unspec",
		Target: "0.0.0.0",
		ICMP:   &core.ICMPConfig{Count: 1},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(j.Message, "SSRF") {
		t.Fatalf("expected 0.0.0.0 to be blocked by SSRF check, got %q", j.Message)
	}

	j2, err := c.Judge(context.Background(), &core.Soul{
		ID:     "icmp-neg",
		Target: "0.0.0.0",
		ICMP:   &core.ICMPConfig{Count: -1},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if j2.Details != nil && math.IsNaN(j2.Details.PacketLoss) {
		t.Fatal("negative count produced NaN packet loss")
	}
}
