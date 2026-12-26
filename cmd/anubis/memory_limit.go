package main

import (
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
)

// applyMemoryLimit tells the Go runtime how much memory the container or
// service may use. Without it the heap grows to twice the live data before it
// is collected, whatever the limit, and the kernel kills the process although
// most of that memory is garbage. GOMEMLIMIT, when set, wins.
func applyMemoryLimit(logger *slog.Logger) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	limit := cgroupMemoryLimit("/proc/self/cgroup", "/sys/fs/cgroup")
	if limit <= 0 {
		return
	}
	// The rest is for memory the runtime does not count.
	soft := limit / 10 * 9
	debug.SetMemoryLimit(soft)
	logger.Info("memory limit found", "limit_bytes", limit, "heap_target_bytes", soft)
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
