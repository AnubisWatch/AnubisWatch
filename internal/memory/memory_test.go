package memory

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestCgroupMemoryLimit(t *testing.T) {
	for _, tt := range []struct {
		name, proc string
		files      map[string]string
		want       int64
	}{
		{"container", "0::/\n", map[string]string{"memory.max": "805306368\n"}, 805306368},
		{"service", "0::/system.slice/anubis.service\n", map[string]string{"system.slice/anubis.service/memory.max": "536870912\n", "system.slice/memory.max": "max\n"}, 536870912},
		{"smaller parent", "0::/system.slice/anubis.service\n", map[string]string{"system.slice/anubis.service/memory.max": "900\n", "memory.max": "800\n"}, 800},
		{"no limit", "0::/a\n", map[string]string{"a/memory.max": "max\n"}, 0},
		{"no files", "0::/a\n", nil, 0},
		{"outside the root", "0::/../../x\n", map[string]string{"memory.max": "700\n"}, 700},
		{"version 1", "5:cpu:/x\n4:memory:/docker/abc\n", map[string]string{"memory/docker/abc/memory.limit_in_bytes": "268435456\n", "memory/memory.limit_in_bytes": "9223372036854771712\n"}, 268435456},
		{"version 1 without limit", "4:memory:/\n", map[string]string{"memory/memory.limit_in_bytes": "9223372036854771712\n"}, 0},
		{"malformed", "nonsense\n", nil, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range tt.files {
				file := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			proc := filepath.Join(t.TempDir(), "cgroup")
			if err := os.WriteFile(proc, []byte(tt.proc), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := cgroupMemoryLimit(proc, root); got != tt.want {
				t.Fatalf("limit = %d, want %d", got, tt.want)
			}
		})
	}
	if got := cgroupMemoryLimit(filepath.Join(t.TempDir(), "missing"), "/"); got != 0 {
		t.Fatalf("limit without a cgroup file = %d", got)
	}
}

func TestMemoryLimitFromEnvironmentWins(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(before)
	t.Setenv("GOMEMLIMIT", "123MiB")
	ApplyLimit(slog.Default())
	if got := debug.SetMemoryLimit(-1); got != before {
		t.Fatalf("limit changed to %d although GOMEMLIMIT is set", got)
	}
}

func TestMachineMemory(t *testing.T) {
	for content, want := range map[string]int64{
		"MemFree: 5 kB\nMemTotal:        2048 kB\n": 2048 * 1024,
		"MemTotal: many kB\n":                       0,
		"":                                          0,
	} {
		file := filepath.Join(t.TempDir(), "meminfo")
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := machineMemory(file); got != want {
			t.Errorf("machineMemory(%q) = %d, want %d", content, got, want)
		}
	}
	if got := machineMemory(filepath.Join(t.TempDir(), "missing")); got != 0 {
		t.Errorf("without the file = %d", got)
	}
	for _, tt := range [][3]int64{{0, 0, 0}, {5, 0, 5}, {0, 5, 5}, {5, 9, 5}, {9, 5, 5}} {
		if got := smallest(tt[0], tt[1]); got != tt[2] {
			t.Errorf("smallest(%d, %d) = %d, want %d", tt[0], tt[1], got, tt[2])
		}
	}
}

var kept []byte

// Garbage must not count: a healthy server would look full.
func TestUsageCountsDataNotGarbage(t *testing.T) {
	const size = 64 << 20
	runtime.GC()
	before := Usage().UsedBytes
	kept = make([]byte, size)
	runtime.GC()
	with := Usage().UsedBytes
	if with < before+size*9/10 {
		t.Fatalf("64 MB of data raised the usage from %d to %d", before, with)
	}
	kept = nil
	runtime.GC()
	if after := Usage().UsedBytes; after > with-size*9/10 {
		t.Fatalf("usage %d after dropping the data, %d with it", after, with)
	}
}

func TestWatchLogsEachChangeOnce(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readings := []uint64{10, 69, 70, 95, 65, 80, 40, 69, 40, 30, 72, 30, 30, 30, 30}
	i := 0
	var reported []bool
	Watch(ctx, slog.New(slog.NewTextHandler(&out, nil)), time.Millisecond, func() core.NodeReport {
		used := readings[i]
		if i++; i == len(readings) {
			cancel()
			i--
		}
		return core.NodeReport{UsedBytes: used * 100, LimitBytes: 100 * 100}
	}, false, func(low bool, _ core.NodeReport) { reported = append(reported, low) })
	if want := []bool{false, false, true, true, true, true, true, true, true, true, true, true, true, false, false}; !slices.Equal(reported, want) {
		t.Fatalf("reported %v, want %v", reported, want)
	}
	if got := out.String(); strings.Count(got, "running low") != 1 || strings.Count(got, "no longer low") != 1 || !strings.Contains(got, "needed_bytes=7000") {
		t.Fatalf("log:\n%s", got)
	}
	if (core.NodeReport{UsedBytes: 1 << 40}).Low() {
		t.Fatal("low without a known limit")
	}
}
