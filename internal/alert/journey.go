package alert

import "github.com/AnubisWatch/anubiswatch/internal/core"

// journeyRule returns rule as it applies to a journey. Thresholds and
// anomalies measure one check (response time, status code, certificate); a
// journey is several checks, so those conditions never hold for it. Otherwise
// "slower than 500 ms" on all monitors would page for every multi-step run.
func journeyRule(rule *core.AlertRule) *core.AlertRule {
	out := *rule
	out.Conditions = journeyConditions(rule.Conditions)
	return &out
}

func journeyConditions(conditions []core.AlertCondition) []core.AlertCondition {
	out := make([]core.AlertCondition, len(conditions))
	for i, cond := range conditions {
		if cond.Type == "threshold" || cond.Type == "anomaly" {
			// A threshold on a metric nobody measures never fires.
			cond = core.AlertCondition{Type: "threshold", Metric: "not_measured_for_journeys"}
		}
		if len(cond.SubConditions) > 0 {
			cond.SubConditions = journeyConditions(cond.SubConditions)
		}
		out[i] = cond
	}
	return out
}
