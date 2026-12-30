package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func testSparseAnomalyEventsSource(m *Manager) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return m.checkAnomaly(core.AlertCondition{Threshold: 1}, &core.Judgment{Duration: 2 * time.Millisecond})
}

func TestSparseAnomalyEvents(t *testing.T) {
	run := func(x int) bool {
		events := []*core.AlertEvent{{}, {}, {}}
		if x >= 0 {
			events[x] = nil
		}
		m := NewManager(&mockAlertStorage{events: events}, newTestLogger())
		return testSparseAnomalyEventsSource(m)
	}
	for _, tc := range []struct {
		input int
		want  bool
	}{
		{-1, true},
		{0, true},
		{1, true},
		{2, true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
