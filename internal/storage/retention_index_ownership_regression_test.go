package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRetentionIndexOwnership(t *testing.T) {
	run := func(mode string) bool {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		at := time.Unix(1700000000, 0)
		save := func(id, soul string, stamp time.Time) {
			if err := db.SaveJudgment(ctx, &core.Judgment{WorkspaceID: "default", ID: id, SoulID: soul, Timestamp: stamp, Status: core.SoulAlive}); err != nil {
				t.Fatal(err)
			}
		}
		save("original", "s", at.Add(-time.Hour))
		id := "original"
		if mode == "other" {
			id = "other"
		}
		if mode != "expired" {
			soul := "s"
			if mode == "moved" {
				soul = "new"
			}
			save(id, soul, at)
		}
		rm := NewRetentionManager(db, core.RetentionConfig{}, "", newTestLogger())
		if err := rm.purgeRawData(at); err != nil {
			t.Fatal(err)
		}
		rows, err := db.QueryJudgments(ctx, "default", "s", at.Add(-time.Hour), at, 0)
		if err != nil || len(rows) != 0 {
			t.Fatal("expired row remains", err)
		}
		j, err := db.GetJudgmentByID(ctx, "default", id)
		cached, cacheErr := db.GetJudgmentNoCtx(id)
		return err == nil && cacheErr == nil && j.Timestamp.Equal(at) && cached.Timestamp.Equal(at)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"other", true},
		{"same", true},
		{"moved", true},
		{"expired", false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
