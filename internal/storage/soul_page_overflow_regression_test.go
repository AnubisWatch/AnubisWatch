package storage

import (
	"context"
	"math"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func testSoulPageOverflowSource(db *CobaltDB, x int) (count int) {
	defer func() {
		if recover() != nil {
			count = -1
		}
	}()
	rows, err := db.ListSouls(context.Background(), "default", 1, x)
	if err != nil {
		return -2
	}
	return len(rows)
}

func TestSoulPageOverflow(t *testing.T) {
	run := func(x int) int {
		db := newTestDB(t)
		defer db.Close()
		for _, id := range []string{"a", "b"} {
			if err := db.SaveSoul(context.Background(), &core.Soul{ID: id}); err != nil {
				t.Fatal(err)
			}
		}
		return testSoulPageOverflowSource(db, x)
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{1, 1},
		{math.MaxInt, 1},
		{0, 1},
		{-1, 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
