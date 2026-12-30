package storage

import (
	"testing"
	"time"
)

func TestFractionalSummaryEdges(t *testing.T) {
	run := func(x int) int {
		db := newTestDB(t)
		defer db.Close()
		if err := db.Put("default/ts/s/1hour/36000", []byte("{}")); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(36000, 0).UTC()
		start, end := stamp.Add(-time.Hour), stamp.Add(time.Duration(x))
		if x > 1 {
			start = stamp.Add(1)
		}
		rows, err := db.summariesByBucket("default", "s", Resolution1Hour, start, end)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	for _, tc := range []struct {
		input int
		want  int
	}{
		{0, 0},
		{1, 1},
		{2000000000, 0},
		{-1, 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
