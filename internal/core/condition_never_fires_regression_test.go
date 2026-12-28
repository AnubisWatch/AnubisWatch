package core

import (
	"errors"
	"testing"
)

// Conditions that can never fire were accepted in silence: an operator who
// wrote "down" for "dead" waited for an alert that could not come.
func TestConditionsThatCannotFireAreRefused(t *testing.T) {
	latency := AlertCondition{Type: "threshold", Metric: "latency", Operator: ">", Value: "500ms"}
	for _, tc := range []struct {
		name  string
		cond  AlertCondition
		field string
	}{
		{"unknown target status", AlertCondition{Type: "status_change", From: "alive", To: "down"}, "conditions[0].to"},
		{"status_for without a status", AlertCondition{Type: "status_for"}, "conditions[0].status"},
		{"empty compound", AlertCondition{Type: "compound", Logic: "and"}, "conditions[0].sub_conditions"},
		{"unknown nested type", AlertCondition{Type: "compound", SubConditions: []AlertCondition{latency, {Type: "cpu"}}}, "conditions[0].sub_conditions[1].type"},
		{"value without meaning", AlertCondition{Type: "threshold", Metric: "latency", Value: "fast"}, "conditions[0].value"},
		{"unmeasured percentage", AlertCondition{Type: "percentage", Metric: "propagation_percent"}, "conditions[0].metric"},
		{"control: duration", latency, ""},
		{"control: status change", AlertCondition{Type: "status_change", From: "alive", To: "dead"}, ""},
		{"control: status_for", AlertCondition{Type: "status_for", Status: "degraded"}, ""},
		{"control: compound", AlertCondition{Type: "compound", SubConditions: []AlertCondition{latency, {Type: "degraded"}}}, ""},
	} {
		err := AlertRule{Conditions: []AlertCondition{tc.cond}}.ValidateMetrics()
		var invalid *ValidationError
		if errors.As(err, &invalid); tc.field == "" {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
		} else if invalid == nil || invalid.Field != tc.field {
			t.Errorf("%s: error = %v, want one about %s", tc.name, err, tc.field)
		}
	}
}
