// Package agent is the host agent's collector and push client (ADR-010).
// The parsers in this file are platform independent: they take the text of
// /proc files, so they are tested with fixtures on any OS. Reading the live
// system is in collector_linux.go.
package agent

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
)

// CPUTimes is one reading of the aggregate "cpu" line of /proc/stat, in
// clock ticks.
type CPUTimes struct {
	Idle  uint64 // idle + iowait: time the CPU had nothing to run
	Total uint64 // all fields except guest (already counted in user/nice)
}

// ParseCPUStat reads the aggregate cpu line of /proc/stat.
func ParseCPUStat(text string) (CPUTimes, error) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		// user nice system idle iowait irq softirq steal guest guest_nice
		var v [10]uint64
		for i := 1; i < len(f) && i <= 10; i++ {
			n, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return CPUTimes{}, fmt.Errorf("cpu field %d: %w", i, err)
			}
			v[i-1] = n
		}
		idle := v[3] + v[4]
		total := v[0] + v[1] + v[2] + v[3] + v[4] + v[5] + v[6] + v[7]
		return CPUTimes{Idle: idle, Total: total}, nil
	}
	return CPUTimes{}, fmt.Errorf("no cpu line in /proc/stat")
}

// CPUPercent is the busy share between two readings, 0-100. Counters that did
// not advance (or went backwards after a reset) give 0.
func CPUPercent(prev, cur CPUTimes) float64 {
	if cur.Total <= prev.Total || cur.Idle < prev.Idle {
		return 0
	}
	total := cur.Total - prev.Total
	idle := cur.Idle - prev.Idle
	if idle > total {
		return 0
	}
	return float64(total-idle) / float64(total) * 100
}

// Memory is a reading of /proc/meminfo, in bytes.
type Memory struct {
	Total, Used, SwapTotal, SwapUsed uint64
}

// ParseMeminfo reads /proc/meminfo. Used is Total - MemAvailable, the figure
// `free` shows: page cache the kernel can drop is not "used". Kernels before
// 3.14 lack MemAvailable; free + buffers + cached stands in for it.
func ParseMeminfo(text string) (Memory, error) {
	kb := map[string]uint64{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		kb[name] = n * 1024 // every value we use is in kB
	}
	total, ok := kb["MemTotal"]
	if !ok || total == 0 {
		return Memory{}, fmt.Errorf("no MemTotal in /proc/meminfo")
	}
	avail, ok := kb["MemAvailable"]
	if !ok {
		avail = kb["MemFree"] + kb["Buffers"] + kb["Cached"]
	}
	m := Memory{Total: total, SwapTotal: kb["SwapTotal"]}
	if avail < total {
		m.Used = total - avail
	}
	if swapFree := kb["SwapFree"]; swapFree < m.SwapTotal {
		m.SwapUsed = m.SwapTotal - swapFree
	}
	return m, nil
}

// ParseLoadavg reads the three load averages from /proc/loadavg.
func ParseLoadavg(text string) (l1, l5, l15 float64, err error) {
	f := strings.Fields(text)
	if len(f) < 3 {
		return 0, 0, 0, fmt.Errorf("short /proc/loadavg")
	}
	var v [3]float64
	for i := range v {
		if v[i], err = strconv.ParseFloat(f[i], 64); err != nil {
			return 0, 0, 0, fmt.Errorf("loadavg field %d: %w", i, err)
		}
	}
	return v[0], v[1], v[2], nil
}

// ParseUptime reads the seconds since boot from /proc/uptime.
func ParseUptime(text string) (uint64, error) {
	f := strings.Fields(text)
	if len(f) < 1 {
		return 0, fmt.Errorf("empty /proc/uptime")
	}
	s, err := strconv.ParseFloat(f[0], 64)
	if err != nil || s < 0 {
		return 0, fmt.Errorf("bad /proc/uptime")
	}
	return uint64(s), nil
}

// Mount is a mounted filesystem worth watching.
type Mount struct {
	Device string
	Path   string
	FSType string
}

// realFS lists filesystems that hold data on a disk (or a network share).
// Everything else (proc, sysfs, tmpfs, overlay, cgroup...) is skipped:
// a container runtime's overlay mounts would drown the real disks, and a
// tmpfs filling up is a memory question.
var realFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true,
	"zfs": true, "f2fs": true, "jfs": true, "reiserfs": true, "ntfs": true,
	"ntfs3": true, "vfat": true, "exfat": true, "ufs": true,
	"nfs": true, "nfs4": true, "cifs": true, "smb3": true, "fuseblk": true,
}

// ParseMounts reads /proc/self/mounts and returns the real filesystems, one
// per device (a bind mount of the same device is reported once, at its
// shortest path) in a stable order.
func ParseMounts(text string) []Mount {
	byDevice := map[string]Mount{}
	var order []string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || !realFS[f[2]] {
			continue
		}
		m := Mount{Device: f[0], Path: unescapeMount(f[1]), FSType: f[2]}
		prev, seen := byDevice[m.Device]
		if !seen {
			order = append(order, m.Device)
			byDevice[m.Device] = m
		} else if len(m.Path) < len(prev.Path) {
			byDevice[m.Device] = m
		}
	}
	out := make([]Mount, 0, len(order))
	for _, d := range order {
		out = append(out, byDevice[d])
	}
	return out
}

// unescapeMount decodes the octal escapes /proc uses for spaces and tabs in
// mount paths ("\040" is a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
