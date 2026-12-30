package storage

import (
	"fmt"
	"testing"
	"time"
)

func TestPreEpochHourlyRange(t *testing.T) {
	run := func(x int64) int {
		db := newTestDB(t)
		defer db.Close()
		if err := db.Put(fmt.Sprintf("default/ts/s/1hour/%d", x), []byte("{}")); err != nil {
			t.Fatal(err)
		}
		from := time.Unix(x, 0).UTC()
		rows, err := db.summariesByBucket("default", "s", Resolution1Hour, from, from.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	for _, tc := range []struct {
		input int64
		want  int
	}{
		{36000, 1},
		{-36000, 1},
		{-72000, 1},
		{0, 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
