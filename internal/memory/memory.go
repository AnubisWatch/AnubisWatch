// Package memory tells how much memory this process may use and how much its
// data needs.
package memory

import (
	"context"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// ApplyLimit tells the Go runtime how much memory the container, service or
// machine has. Without it the heap grows to twice the live data before it is
// collected, whatever the limit, and the kernel kills the process although
// most of that memory is garbage. GOMEMLIMIT, when set, wins.
func ApplyLimit(logger *slog.Logger) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	limit := Limit()
	if limit <= 0 {
		return
	}
	// The rest is for memory the runtime does not count.
	soft := limit / 10 * 9
	debug.SetMemoryLimit(soft)
	logger.Info("memory limit found", "limit_bytes", limit, "heap_target_bytes", soft)
}

// Limit returns the memory this process may use: the limit of its container or
// service, or the memory of the machine when that is smaller or the only one.
// It is 0 where neither can be read.
var Limit = sync.OnceValue(func() int64 {
	return smallest(cgroupMemoryLimit("/proc/self/cgroup", "/sys/fs/cgroup"), machineMemory("/proc/meminfo"))
})

func smallest(a, b int64) int64 {
	if a <= 0 || (b > 0 && b < a) {
		return b
	}
	return a
}

// Usage returns the last reading of the disk (see ReadDisk) and the memory the process cannot do without: the data that
// survived the last garbage collection and what the runtime itself holds. The
// resident size would say little: with a limit the heap may fill up to it with
// garbage before it is collected, however little of it is needed.
func Usage() core.NodeReport {
	samples := []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
	}
	metrics.Read(samples)
	value := func(i int) uint64 {
		if samples[i].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return samples[i].Value.Uint64()
	}
	used := value(0)
	if total, heap := value(1), value(2)+value(3)+value(4)+value(5); total > heap {
		used += total - heap
	}
	return addDisk(core.NodeReport{UsedBytes: used, LimitBytes: uint64(max(Limit(), 0))})
}

// clearReadings in a row must be well below the limit before a shortage is over.
// The number is as of the last garbage collection: just after a start it may
// not include all the data yet.
const clearReadings = 3

// Watch writes a warning to the log when the process comes close to its memory
// limit, and a note when it is well clear of it again: the need rises and falls
// with every snapshot, and each crossing would be another line. low is whether
// it was short of memory when it last ran. Every reading goes to report.
func Watch(ctx context.Context, logger *slog.Logger, every time.Duration, usage func() core.NodeReport, low bool, report func(low bool, now core.NodeReport)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	logged := false
	readings := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := usage()
		switch {
		case now.Low():
			low, readings = true, 0
		case low && now.UsedBytes <= now.LimitBytes/10*6:
			if readings++; readings >= clearReadings {
				low = false
			}
		default:
			readings = 0
		}
		if low && !logged && now.Low() {
			logged = true
			logger.Warn("running low on memory: give this server more, or lower storage.timeseries.retention",
				"needed_bytes", now.UsedBytes, "limit_bytes", now.LimitBytes)
		} else if !low && logged {
			logged = false
			logger.Info("no longer low on memory", "needed_bytes", now.UsedBytes, "limit_bytes", now.LimitBytes)
		}
		report(low, now)
	}
}

// machineMemory returns MemTotal of a /proc/meminfo file, or 0.
func machineMemory(file string) int64 {
	data, err := os.ReadFile(file) // #nosec G304 -- fixed path, a parameter for tests
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "MemTotal:" && fields[2] == "kB" {
			if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil && kb > 0 && kb < 1<<50 {
				return kb * 1024
			}
		}
	}
	return 0
}

// cgroupMemoryLimit returns the smallest memory limit of the process's control
// group and its parents, or 0 when there is none.
func cgroupMemoryLimit(procFile, root string) int64 {
	data, err := os.ReadFile(procFile) // #nosec G304 -- fixed path, a parameter for tests
	if err != nil {
		return 0
	}
	limit := int64(math.MaxInt64)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		// hierarchy-ID:controllers:path; version 2 has no controllers.
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		base, file := root, "memory.max"
		if parts[1] != "" {
			if !strings.Contains(","+parts[1]+",", ",memory,") {
				continue
			}
			base, file = filepath.Join(root, "memory"), "memory.limit_in_bytes"
		}
		// path.Clean keeps a "/.." prefix, seen from inside a container, at the root.
		for dir := path.Clean("/" + parts[2]); ; dir = path.Dir(dir) {
			raw, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(dir), file)) // #nosec G304 -- cgroup file system
			if err == nil {
				if v, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && v > 0 {
					limit = min(limit, v)
				}
			}
			if dir == "/" {
				break
			}
		}
	}
	// Version 1 reports "no limit" as a number close to the maximum.
	if limit >= 1<<60 {
		return 0
	}
	return limit
}
