package storage

import (
	"context"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestFailedRecordEncoding(t *testing.T) {
	run := func(x int) bool {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		s := &core.Soul{ID: "s", Name: "original"}
		if err := db.SaveSoul(ctx, s); err != nil {
			t.Fatal(err)
		}
		s.Name = "replacement"
		s.CreatedAt = time.Date(x, 1, 1, 0, 0, 0, 0, time.UTC)
		err := db.SaveSoul(ctx, s)
		v, getErr := db.GetSoul(ctx, "default", "s")
		if err != nil && (getErr != nil || v.Name != "original") {
			t.Fatal("lost original")
		}
		return err == nil
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{2020, true},
		{10000, false},
		{9999, true},
		{-1, false},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
