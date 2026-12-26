package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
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
	applyMemoryLimit(slog.Default())
	if got := debug.SetMemoryLimit(-1); got != before {
		t.Fatalf("limit changed to %d although GOMEMLIMIT is set", got)
	}
}
