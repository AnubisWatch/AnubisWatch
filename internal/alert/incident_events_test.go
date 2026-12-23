package alert

import (
	"fmt"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestAppendIncidentEventKeepsFirstAndLatest(t *testing.T) {
	var events []core.AlertEvent
	for i := range 3 * maxIncidentEvents {
		before := append([]core.AlertEvent(nil), events...)
		next := appendIncidentEvent(events, core.AlertEvent{ID: fmt.Sprint(i)})
		for j := range before {
			if events[j].ID != before[j].ID {
				t.Fatalf("append %d changed the previous list, which a reader may hold", i)
			}
		}
		events = next
		if want := min(i+1, maxIncidentEvents); len(events) != want {
			t.Fatalf("after %d events: kept %d, want %d", i+1, len(events), want)
		}
	}
	if events[0].ID != "0" {
		t.Errorf("opening event = %s, want 0", events[0].ID)
	}
	for i := 1; i < len(events); i++ {
		if want := fmt.Sprint(2*maxIncidentEvents + i); events[i].ID != want {
			t.Fatalf("event %d = %s, want %s", i, events[i].ID, want)
		}
	}

	// An incident that outgrew the bound under an earlier version shrinks.
	long := make([]core.AlertEvent, 1000)
	if got := len(appendIncidentEvent(long, core.AlertEvent{})); got != maxIncidentEvents {
		t.Errorf("oversized incident kept %d events, want %d", got, maxIncidentEvents)
	}
}
