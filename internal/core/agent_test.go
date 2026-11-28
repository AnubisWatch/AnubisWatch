package core

import (
	"strings"
	"testing"
	"time"
)

func dur(d time.Duration) Duration { return Duration{Duration: d} }

func TestAgentConfigValidate(t *testing.T) {
	tests := []struct {
		name string
		cfg  AgentConfig
		bad  string
	}{
		{"empty is fine", AgentConfig{}, ""},
		{"sane", AgentConfig{CPU: AgentThreshold{Warn: 80, Crit: 95, For: dur(time.Minute)}}, ""},
		{"over 100", AgentConfig{Disk: AgentThreshold{Warn: 101}}, "disk_percent"},
		{"negative", AgentConfig{Memory: AgentThreshold{Crit: -1}}, "memory_percent"},
		{"crit below warn", AgentConfig{CPU: AgentThreshold{Warn: 90, Crit: 80}}, "crit"},
		{"for too long", AgentConfig{CPU: AgentThreshold{Warn: 80, For: dur(48 * time.Hour)}}, "for"},
	}
	for _, tt := range tests {
		err := tt.cfg.Validate("")
		if tt.bad == "" && err != nil {
			t.Errorf("%s: unexpected error %v", tt.name, err)
		}
		if tt.bad != "" && (err == nil || !strings.Contains(err.Error(), tt.bad)) {
			t.Errorf("%s: error %v should mention %q", tt.name, err, tt.bad)
		}
	}
}

func TestAgentSampleValidate(t *testing.T) {
	good := AgentSample{CPUPercent: 10, MemoryUsed: 1, MemoryTotal: 2, Disks: []AgentDisk{{Mount: "/", Used: 1, Total: 2}}}
	if err := good.Validate(); err != nil {
		t.Fatalf("good sample rejected: %v", err)
	}
	bad := map[string]AgentSample{
		"cpu over":     {CPUPercent: 101},
		"mem over":     {MemoryUsed: 3, MemoryTotal: 2},
		"swap over":    {SwapUsed: 3, SwapTotal: 2},
		"disk over":    {Disks: []AgentDisk{{Mount: "/", Used: 3, Total: 2}}},
		"no mount":     {Disks: []AgentDisk{{Used: 1, Total: 2}}},
		"too many":     {Disks: make([]AgentDisk, MaxAgentDisks+1)},
		"long host":    {Hostname: strings.Repeat("a", MaxAgentText+1)},
		"negative avg": {Load1: -1},
	}
	for name, s := range bad {
		if s.Disks != nil && name == "too many" {
			for i := range s.Disks {
				s.Disks[i] = AgentDisk{Mount: "/m", Total: 1}
			}
		}
		if err := s.Validate(); err == nil {
			t.Errorf("%s: sample should be rejected", name)
		}
	}
}

func TestAgentStateSustainedBreach(t *testing.T) {
	cfg := AgentConfig{CPU: AgentThreshold{Warn: 80, Crit: 95, For: dur(2 * time.Minute)}}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := &AgentState{}

	st.Apply(cfg, AgentSample{CPUPercent: 90}, t0)
	if status, _ := st.Evaluate(cfg, t0); status != SoulAlive {
		t.Fatalf("a fresh breach must not trip before 'for': got %s", status)
	}
	st.Apply(cfg, AgentSample{CPUPercent: 91}, t0.Add(time.Minute))
	if status, _ := st.Evaluate(cfg, t0.Add(time.Minute)); status != SoulAlive {
		t.Fatalf("1m of 2m: got %s", status)
	}
	st.Apply(cfg, AgentSample{CPUPercent: 92}, t0.Add(2*time.Minute))
	status, msg := st.Evaluate(cfg, t0.Add(2*time.Minute))
	if status != SoulDegraded || !strings.Contains(msg, "CPU at 92.0% (warn at 80%)") {
		t.Fatalf("sustained warn: got %s %q", status, msg)
	}

	// Crit starts its own clock when the value first reaches it.
	st.Apply(cfg, AgentSample{CPUPercent: 97}, t0.Add(3*time.Minute))
	if status, _ := st.Evaluate(cfg, t0.Add(3*time.Minute)); status != SoulDegraded {
		t.Fatalf("crit just started, warn still sustained: got %s", status)
	}
	st.Apply(cfg, AgentSample{CPUPercent: 97}, t0.Add(5*time.Minute))
	if status, _ := st.Evaluate(cfg, t0.Add(5*time.Minute)); status != SoulDead {
		t.Fatalf("sustained crit: got %s", status)
	}

	// A dip below resets the clock.
	st.Apply(cfg, AgentSample{CPUPercent: 10}, t0.Add(6*time.Minute))
	if status, _ := st.Evaluate(cfg, t0.Add(6*time.Minute)); status != SoulAlive || len(st.Breach) != 0 {
		t.Fatalf("recovery: got %s breach=%v", status, st.Breach)
	}
	st.Apply(cfg, AgentSample{CPUPercent: 90}, t0.Add(7*time.Minute))
	if status, _ := st.Evaluate(cfg, t0.Add(7*time.Minute)); status != SoulAlive {
		t.Fatalf("clock must restart after a dip: got %s", status)
	}
}

func TestAgentStateDiskPerMountAndMemory(t *testing.T) {
	cfg := AgentConfig{
		Memory: AgentThreshold{Crit: 90},
		Disk:   AgentThreshold{Warn: 80, Crit: 95},
	}
	now := time.Now()
	st := &AgentState{}
	st.Apply(cfg, AgentSample{
		MemoryUsed: 50, MemoryTotal: 100,
		Disks: []AgentDisk{{"/", 50, 100}, {"/var", 96, 100}, {"/data", 85, 100}},
	}, now)
	status, msg := st.Evaluate(cfg, now)
	if status != SoulDead {
		t.Fatalf("one crit mount kills the soul: got %s", status)
	}
	if !strings.Contains(msg, "disk /var at 96.0%") || !strings.Contains(msg, "disk /data at 85.0%") || strings.Contains(msg, "disk /  ") {
		t.Fatalf("message must name the offending mounts: %q", msg)
	}
	if strings.Index(msg, "/var") > strings.Index(msg, "/data") {
		t.Fatalf("crit comes before warn: %q", msg)
	}
}

func TestAgentStateIgnoresUnknownTotalsAndDisabledMetrics(t *testing.T) {
	cfg := AgentConfig{Memory: AgentThreshold{Crit: 10}}
	now := time.Now()
	st := &AgentState{}
	st.Apply(cfg, AgentSample{CPUPercent: 100, MemoryUsed: 0, MemoryTotal: 0}, now)
	if status, _ := st.Evaluate(cfg, now); status != SoulAlive {
		t.Fatalf("unknown memory total and disabled cpu must not trip: got %s", status)
	}
}

func TestSoulAgentOnlyOnHeartbeat(t *testing.T) {
	s := Soul{Name: "x", Type: CheckTCP, Target: "example.com:80", Agent: &AgentConfig{}}
	if err := s.validateFields(""); err == nil || !strings.Contains(err.Error(), "agent") {
		t.Fatalf("agent block on a tcp soul must be rejected, got %v", err)
	}
	h := Soul{Name: "x", Type: CheckHeartbeat, Agent: &AgentConfig{CPU: AgentThreshold{Warn: 200}}}
	_ = h.EnsureHeartbeatToken()
	if err := h.validateFields(""); err == nil || !strings.Contains(err.Error(), "cpu_percent") {
		t.Fatalf("bad threshold must be rejected, got %v", err)
	}
}
