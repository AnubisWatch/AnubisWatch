package statuspage

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func testNegativeHistorySizeSource(days int) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	data := NewHandler(&mockRepository{}).buildUptimeData(&core.StatusPage{UptimeDays: days}, nil)
	return len(data.Days) == 0
}

func TestNegativeHistorySize(t *testing.T) {
	run := func(x int) bool { return testNegativeHistorySizeSource(x) }
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{1, true},
		{-1, true},
		{0, true},
		{-100, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
