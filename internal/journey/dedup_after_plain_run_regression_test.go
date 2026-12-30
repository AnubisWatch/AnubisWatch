package journey

import (
	"context"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestDedupAfterPlainRun(t *testing.T) {
	run := func(mode string) bool {
		e, j, _ := auditJourneyFixture(t, true)
		ctx := context.Background()
		if e.executeJourneyRun(ctx, j, true) == nil {
			t.Fatal("missing initial run")
		}
		if mode != "repeat" {
			plain := *j
			plain.Steps = []core.JourneyStep{{Type: "fixture-unsupported"}}
			saved, err := e.executeJourneyRunResult(ctx, &plain, mode != "manual")
			if err != nil || saved == nil || saved.Status != core.SoulDead {
				t.Fatal(saved, err)
			}
		}
		saved := e.executeJourneyRun(ctx, j, true)
		if mode == "again" {
			saved = e.executeJourneyRun(ctx, j, true)
		}
		return saved != nil
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"repeat", false},
		{"scheduled", true},
		{"manual", true},
		{"again", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
