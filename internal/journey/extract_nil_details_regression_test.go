package journey

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestExtractVariablesHandlesNilJudgmentDetails(t *testing.T) {
	exec := NewExecutor(nil, newTestLogger())
	rules := map[string]core.ExtractionRule{
		"tok": {From: "body", Path: "$.tok"},
		"hdr": {From: "header", Path: "X-Test"},
		"ck":  {From: "cookie", Path: "sid"},
	}

	if got := exec.extractVariables(nil, rules); len(got) != 0 {
		t.Fatalf("nil judgment extracted %v, want empty", got)
	}
	if got := exec.extractVariables(&core.Judgment{
		ID:        "j-nil",
		Status:    core.SoulAlive,
		Timestamp: time.Now(),
		Details:   nil,
	}, rules); len(got) != 0 {
		t.Fatalf("nil Details extracted %v, want empty", got)
	}

	full := &core.Judgment{
		ID:        "j-full",
		Status:    core.SoulAlive,
		Timestamp: time.Now(),
		Details: &core.JudgmentDetails{
			ResponseBody:    `{"tok":"ok"}`,
			ResponseHeaders: map[string]string{"X-Test": "hdr-ok", "Set-Cookie": "sid=ck-ok; Path=/"},
		},
	}
	got := exec.extractVariables(full, rules)
	if got["tok"] != "ok" || got["hdr"] != "hdr-ok" || got["ck"] != "ck-ok" {
		t.Fatalf("non-nil Details extracted %v, want tok=ok hdr=hdr-ok ck=ck-ok", got)
	}
	_ = context.Background()
}
