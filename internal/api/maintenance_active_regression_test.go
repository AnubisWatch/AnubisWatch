package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The stored dates of a recurring window are those of its first occurrence;
// clients cannot tell from them that a later occurrence is in force.
func TestMaintenanceWindowResponseReportsRecurringWindowActive(t *testing.T) {
	now := time.Now().UTC()
	window := core.MaintenanceWindow{
		ID: "w1", Name: "Nightly", Enabled: true, Recurring: "daily",
		StartTime: now.Add(-24*time.Hour - time.Minute), EndTime: now.Add(-24*time.Hour + time.Hour),
	}
	once := window
	once.Recurring = ""
	disabled := window
	disabled.Enabled = false
	for name, tc := range map[string]struct {
		window core.MaintenanceWindow
		active bool
	}{"second occurrence": {window, true}, "one-time, over": {once, false}, "disabled": {disabled, false}} {
		data, err := json.Marshal(newMaintenanceWindowResponse(&tc.window))
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			ID     string `json:"id"`
			Active *bool  `json:"active"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.ID != "w1" || got.Active == nil || *got.Active != tc.active {
			t.Errorf("%s: %s, want active %v", name, data, tc.active)
		}
	}
}
