package core

import (
	"math"
	"testing"
)

func TestAgentValidationRejectsNaN(t *testing.T) {
	if err := (AgentSample{CPUPercent: math.NaN()}).Validate(); err == nil {
		t.Fatal("expected CPUPercent=NaN to fail validation")
	}
	for _, tc := range []struct {
		name string
		cfg  AgentConfig
	}{
		{"cpu_warn", AgentConfig{CPU: AgentThreshold{Warn: math.NaN()}}},
		{"cpu_crit", AgentConfig{CPU: AgentThreshold{Crit: math.NaN()}}},
		{"mem_warn", AgentConfig{Memory: AgentThreshold{Warn: math.NaN()}}},
		{"disk_crit", AgentConfig{Disk: AgentThreshold{Crit: math.NaN()}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(""); err == nil {
				t.Fatalf("expected %s NaN threshold to fail validation", tc.name)
			}
		})
	}
	if err := (AgentSample{CPUPercent: 50, Load1: 1}).Validate(); err != nil {
		t.Fatalf("valid sample rejected: %v", err)
	}
	if err := (AgentConfig{CPU: AgentThreshold{Warn: 70, Crit: 90}}).Validate(""); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}
