package main

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Whoever copied the example configuration got rules that never alerted: a
// rule without enabled: true is off, and two of its metrics do not exist.
func TestExampleConfigurationRulesCanAlert(t *testing.T) {
	t.Setenv("ANUBIS_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	cfg, err := core.LoadConfig("../../configs/anubis.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Verdicts.Rules) == 0 {
		t.Fatal("control: the example has no rules")
	}
	for _, rule := range cfg.Verdicts.Rules {
		if !rule.Enabled {
			t.Errorf("rule %q is off", rule.Name)
		}
		if !rule.AutoResolve {
			t.Errorf("rule %q never reports a recovery", rule.Name)
		}
		if err := rule.ValidateMetrics(); err != nil {
			t.Errorf("rule %q: %v", rule.Name, err)
		}
	}
}
