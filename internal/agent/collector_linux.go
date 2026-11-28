//go:build linux

package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Supported reports whether this platform can collect samples.
const Supported = true

// Collector reads the live system. CPU use is a delta between two readings,
// so the first Sample waits briefly to have a baseline.
type Collector struct {
	// ProcRoot is where /proc is mounted; tests point it at fixtures.
	ProcRoot string
	// Version is reported in every sample.
	Version string

	hostname string
	prev     CPUTimes
	havePrev bool
	// sleep waits for the baseline CPU interval; tests replace it.
	sleep func(time.Duration)
}

// NewCollector returns a collector for the running host.
func NewCollector(version string) *Collector {
	host, _ := os.Hostname()
	return &Collector{ProcRoot: "/proc", Version: version, hostname: host, sleep: time.Sleep}
}

func (c *Collector) read(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(c.ProcRoot, name))
	return string(b), err
}

func (c *Collector) cpu() (CPUTimes, error) {
	text, err := c.read("stat")
	if err != nil {
		return CPUTimes{}, err
	}
	return ParseCPUStat(text)
}

// Sample takes one reading of the host.
func (c *Collector) Sample() (core.AgentSample, error) {
	s := core.AgentSample{Hostname: c.hostname, Version: c.Version}

	cur, err := c.cpu()
	if err != nil {
		return s, fmt.Errorf("cpu: %w", err)
	}
	if !c.havePrev {
		// First sample: take a short baseline so it has a delta too.
		c.prev, c.havePrev = cur, true
		c.sleep(500 * time.Millisecond)
		if cur, err = c.cpu(); err != nil {
			return s, fmt.Errorf("cpu: %w", err)
		}
	}
	s.CPUPercent = CPUPercent(c.prev, cur)
	c.prev = cur

	text, err := c.read("meminfo")
	if err != nil {
		return s, fmt.Errorf("memory: %w", err)
	}
	mem, err := ParseMeminfo(text)
	if err != nil {
		return s, fmt.Errorf("memory: %w", err)
	}
	s.MemoryTotal, s.MemoryUsed, s.SwapTotal, s.SwapUsed = mem.Total, mem.Used, mem.SwapTotal, mem.SwapUsed

	// Load and uptime are nice to have: a container may hide them.
	if text, err := c.read("loadavg"); err == nil {
		s.Load1, s.Load5, s.Load15, _ = ParseLoadavg(text)
	}
	if text, err := c.read("uptime"); err == nil {
		s.UptimeSec, _ = ParseUptime(text)
	}

	mounts, err := c.read("self/mounts")
	if err != nil {
		return s, fmt.Errorf("mounts: %w", err)
	}
	for _, m := range ParseMounts(mounts) {
		if len(s.Disks) >= core.MaxAgentDisks {
			break
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(m.Path, &st); err != nil || st.Blocks == 0 {
			continue // unmounted meanwhile, or no permission: skip, do not fail
		}
		bsize := uint64(st.Bsize)
		// Same arithmetic as df: capacity is what is used plus what an
		// ordinary user can still allocate, so a disk whose reserved blocks
		// are all that is left reads 100%, as df shows it.
		used := (st.Blocks - st.Bfree) * bsize
		total := used + st.Bavail*bsize
		if total == 0 {
			continue
		}
		s.Disks = append(s.Disks, core.AgentDisk{Mount: m.Path, Used: used, Total: total})
	}
	return s, nil
}
