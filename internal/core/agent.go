package core

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// Host agent. An agent soul is a heartbeat soul that also carries an Agent
// block: the agent pushes a resource sample every interval, the sample counts
// as the ping (so silence still judges the soul dead), and the thresholds in
// AgentConfig turn the latest sample into degraded or dead. See ADR-010.

const (
	// MaxAgentDisks bounds the mounts one sample may carry.
	MaxAgentDisks = 64
	// MaxAgentText bounds hostname, version and mount strings.
	MaxAgentText = 256
	// MaxAgentSampleBytes bounds a pushed sample body.
	MaxAgentSampleBytes = 16 << 10
	// MaxAgentFor bounds a threshold's sustained-duration requirement.
	MaxAgentFor = 24 * time.Hour
)

// AgentThreshold flags a metric (a percentage, 0-100) that stays at or above
// Warn (degraded) or Crit (dead) for at least For. Zero disables a level.
type AgentThreshold struct {
	Warn float64  `json:"warn,omitempty" yaml:"warn,omitempty"`
	Crit float64  `json:"crit,omitempty" yaml:"crit,omitempty"`
	For  Duration `json:"for,omitzero" yaml:"for,omitempty"`
}

func (t AgentThreshold) enabled() bool { return t.Warn > 0 || t.Crit > 0 }

// AgentConfig holds a host agent soul's alerting thresholds.
type AgentConfig struct {
	CPU    AgentThreshold `json:"cpu_percent,omitzero" yaml:"cpu_percent,omitempty"`
	Memory AgentThreshold `json:"memory_percent,omitzero" yaml:"memory_percent,omitempty"`
	// Disk applies to every mount in the sample.
	Disk AgentThreshold `json:"disk_percent,omitzero" yaml:"disk_percent,omitempty"`
}

// Validate checks the thresholds, naming fields under prefix.
func (c AgentConfig) Validate(prefix string) error {
	for _, m := range []struct {
		name string
		t    AgentThreshold
	}{{"cpu_percent", c.CPU}, {"memory_percent", c.Memory}, {"disk_percent", c.Disk}} {
		field := prefix + "agent." + m.name
		if math.IsNaN(m.t.Warn) || m.t.Warn < 0 || m.t.Warn > 100 || math.IsNaN(m.t.Crit) || m.t.Crit < 0 || m.t.Crit > 100 {
			return &ConfigError{Field: field, Message: "warn and crit must be between 0 and 100"}
		}
		if m.t.Warn > 0 && m.t.Crit > 0 && m.t.Crit < m.t.Warn {
			return &ConfigError{Field: field + ".crit", Message: "crit cannot be below warn"}
		}
		if m.t.For.Duration < 0 || m.t.For.Duration > MaxAgentFor {
			return &ConfigError{Field: field + ".for", Message: fmt.Sprintf("for must be between 0 and %s", MaxAgentFor)}
		}
	}
	return nil
}

// AgentDisk is one mounted filesystem in a sample.
type AgentDisk struct {
	Mount string `json:"mount"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

// Percent is the used share of the disk, 0 when the size is unknown.
func (d AgentDisk) Percent() float64 { return percent(d.Used, d.Total) }

// AgentSample is one resource reading pushed by a host agent.
type AgentSample struct {
	Hostname    string      `json:"hostname,omitempty"`
	Version     string      `json:"version,omitempty"`
	UptimeSec   uint64      `json:"uptime_seconds,omitempty"`
	CPUPercent  float64     `json:"cpu_percent"`
	Load1       float64     `json:"load1"`
	Load5       float64     `json:"load5"`
	Load15      float64     `json:"load15"`
	MemoryUsed  uint64      `json:"memory_used"`
	MemoryTotal uint64      `json:"memory_total"`
	SwapUsed    uint64      `json:"swap_used"`
	SwapTotal   uint64      `json:"swap_total"`
	Disks       []AgentDisk `json:"disks,omitempty"`
}

// MemoryPercent is the used share of memory, 0 when the size is unknown.
func (s AgentSample) MemoryPercent() float64 { return percent(s.MemoryUsed, s.MemoryTotal) }

// Validate rejects samples that are malformed or implausible, so a
// misbehaving agent cannot store junk or unbounded data.
func (s AgentSample) Validate() error {
	if math.IsNaN(s.CPUPercent) || s.CPUPercent < 0 || s.CPUPercent > 100 {
		return fmt.Errorf("cpu_percent must be between 0 and 100")
	}
	for _, v := range []float64{s.Load1, s.Load5, s.Load15} {
		if v < 0 || v != v || v > 1e6 {
			return fmt.Errorf("load averages must be between 0 and 1000000")
		}
	}
	if s.MemoryUsed > s.MemoryTotal || s.SwapUsed > s.SwapTotal {
		return fmt.Errorf("used cannot exceed total")
	}
	if len(s.Disks) > MaxAgentDisks {
		return fmt.Errorf("at most %d disks per sample", MaxAgentDisks)
	}
	if len(s.Hostname) > MaxAgentText || len(s.Version) > MaxAgentText {
		return fmt.Errorf("hostname and version are limited to %d bytes", MaxAgentText)
	}
	for _, d := range s.Disks {
		if d.Mount == "" || len(d.Mount) > MaxAgentText {
			return fmt.Errorf("disk mount must be 1-%d bytes", MaxAgentText)
		}
		if d.Used > d.Total {
			return fmt.Errorf("disk %q: used cannot exceed total", d.Mount)
		}
	}
	return nil
}

// AgentState is the replicated record of a host agent soul: its latest sample
// and, per threshold level, since when the metric has been continuously at or
// above it (so a "for" duration survives a restart or a change of owner).
type AgentState struct {
	SoulID      string               `json:"soul_id"`
	WorkspaceID string               `json:"workspace_id"`
	At          time.Time            `json:"at"`
	Sample      AgentSample          `json:"sample"`
	Breach      map[string]time.Time `json:"breach,omitempty"`
}

// AgentStateKey is the storage key of a soul's agent state.
func AgentStateKey(workspaceID, soulID string) string {
	if workspaceID == "" {
		workspaceID = "default"
	}
	return workspaceID + "/agents/" + soulID
}

type agentReading struct {
	key   string // breach key prefix, e.g. "cpu" or "disk:/var"
	label string // human name, e.g. "CPU" or "disk /var"
	value float64
	th    AgentThreshold
}

func (c AgentConfig) readings(s AgentSample) []agentReading {
	var out []agentReading
	if c.CPU.enabled() {
		out = append(out, agentReading{"cpu", "CPU", s.CPUPercent, c.CPU})
	}
	if c.Memory.enabled() && s.MemoryTotal > 0 {
		out = append(out, agentReading{"memory", "memory", s.MemoryPercent(), c.Memory})
	}
	if c.Disk.enabled() {
		for _, d := range s.Disks {
			if d.Total > 0 {
				out = append(out, agentReading{"disk:" + d.Mount, "disk " + d.Mount, d.Percent(), c.Disk})
			}
		}
	}
	return out
}

// Apply records a new sample taken at now and refreshes the breach start of
// every level the sample is at or above; levels it fell below are forgotten.
func (st *AgentState) Apply(cfg AgentConfig, sample AgentSample, now time.Time) {
	st.At = now
	sample.Disks = slices.Clone(sample.Disks)
	st.Sample = sample
	next := map[string]time.Time{}
	for _, r := range cfg.readings(sample) {
		for _, lv := range []struct {
			name  string
			floor float64
		}{{"warn", r.th.Warn}, {"crit", r.th.Crit}} {
			if lv.floor <= 0 || r.value < lv.floor {
				continue
			}
			key := r.key + "|" + lv.name
			if since, ok := st.Breach[key]; ok {
				next[key] = since
			} else {
				next[key] = now
			}
		}
	}
	if len(next) == 0 {
		next = nil
	}
	st.Breach = next
}

// Evaluate turns the state into a status: SoulDead for a sustained crit
// breach, SoulDegraded for a sustained warn breach, SoulAlive otherwise. The
// message names every sustained breach, worst first.
func (st *AgentState) Evaluate(cfg AgentConfig, now time.Time) (SoulStatus, string) {
	var crit, warn []string
	for _, r := range cfg.readings(st.Sample) {
		sustained := func(level string, floor float64) bool {
			if floor <= 0 || r.value < floor {
				return false
			}
			since, ok := st.Breach[r.key+"|"+level]
			return ok && now.Sub(since) >= r.th.For.Duration
		}
		switch {
		case sustained("crit", r.th.Crit):
			crit = append(crit, fmt.Sprintf("%s at %.1f%% (crit at %g%%)", r.label, r.value, r.th.Crit))
		case sustained("warn", r.th.Warn):
			warn = append(warn, fmt.Sprintf("%s at %.1f%% (warn at %g%%)", r.label, r.value, r.th.Warn))
		}
	}
	sort.Strings(crit)
	sort.Strings(warn)
	switch {
	case len(crit) > 0:
		return SoulDead, strings.Join(append(crit, warn...), "; ")
	case len(warn) > 0:
		return SoulDegraded, strings.Join(warn, "; ")
	}
	return SoulAlive, ""
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}

// HostDisk is one mount's usage in a HostMetrics reading.
type HostDisk struct {
	Mount   string  `json:"m"`
	Percent float64 `json:"p"`
}

// HostMetrics is the compact form of a sample stored on its judgment:
// percentages and load, no byte counts, so a month of 15s history stays small.
type HostMetrics struct {
	CPU    float64    `json:"cpu"`
	Memory float64    `json:"mem"`
	Swap   float64    `json:"swap"`
	Load1  float64    `json:"load1"`
	Disks  []HostDisk `json:"disks,omitempty"`
}

// SwapPercent is the used share of swap, 0 when there is none.
func (s AgentSample) SwapPercent() float64 { return percent(s.SwapUsed, s.SwapTotal) }

// HostMetrics reduces the sample to what history keeps.
func (s AgentSample) HostMetrics() *HostMetrics {
	h := &HostMetrics{CPU: s.CPUPercent, Memory: s.MemoryPercent(), Swap: s.SwapPercent(), Load1: s.Load1}
	for _, d := range s.Disks {
		if d.Total > 0 {
			h.Disks = append(h.Disks, HostDisk{Mount: d.Mount, Percent: d.Percent()})
		}
	}
	return h
}
