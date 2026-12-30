package storage

import (
	"context"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestJourneyWriteFailureIndex(t *testing.T) {
	run := func(x string) bool {
		db := newTestDB(t)
		defer db.Close()
		if x != "ok" {
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}
		err := db.SaveJourney(context.Background(), &core.JourneyConfig{ID: "j", WorkspaceID: x})
		if (err == nil) != (x == "ok") {
			t.Fatal("unexpected write result", err)
		}
		_, ok := db.journeyIndex["j"]
		return ok
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"ok", true},
		{"closed", false},
		{"default", false},
		{"", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
