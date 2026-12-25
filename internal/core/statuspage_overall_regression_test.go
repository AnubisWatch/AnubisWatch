package core

import "testing"

func TestOverallStatusWording(t *testing.T) {
	for _, tc := range []struct {
		name          string
		souls         []string
		status, title string
	}{
		{"one of two down", []string{"alive", "dead"}, "major_outage", "Partial Outage"},
		{"all down", []string{"dead", "dead"}, "major_outage", "Major Outage"},
		{"down during maintenance elsewhere", []string{"embalmed", "dead"}, "major_outage", "Partial Outage"},
		{"slow during maintenance elsewhere", []string{"embalmed", "degraded"}, "degraded", "Degraded Performance"},
		{"maintenance", []string{"alive", "embalmed"}, "operational", "Maintenance in Progress"},
		{"all well", []string{"alive"}, "operational", "All Systems Operational"},
	} {
		souls := make([]SoulStatusInfo, 0, len(tc.souls))
		for _, status := range tc.souls {
			souls = append(souls, SoulStatusInfo{Status: status})
		}
		if got := CalculateOverallStatus(souls); got.Status != tc.status || got.Title != tc.title {
			t.Errorf("%s: %s %q, want %s %q", tc.name, got.Status, got.Title, tc.status, tc.title)
		}
	}
}
