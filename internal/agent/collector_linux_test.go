//go:build linux

package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The first sample takes a baseline reading and a second one half a second
// later; CPU use must come from the difference, not be zero.
func TestFirstSampleHasACPUDelta(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("stat", "cpu  100 0 100 700 100 0 0 0 0 0\n")
	write("meminfo", "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	write("self/mounts", "proc /proc proc rw 0 0\n")

	c := NewCollector("test")
	c.ProcRoot = root
	c.sleep = func(time.Duration) {
		// 100 ticks pass: 60 busy (user+system), 40 idle.
		write("stat", "cpu  130 0 130 740 100 0 0 0 0 0\n")
	}
	s, err := c.Sample()
	if err != nil || s.CPUPercent != 60 {
		t.Fatalf("first sample cpu = %v (%v), want 60", s.CPUPercent, err)
	}
	// Next sample compares against the previous one.
	write("stat", "cpu  130 0 130 840 100 0 0 0 0 0\n")
	if s, err = c.Sample(); err != nil || s.CPUPercent != 0 {
		t.Fatalf("idle interval cpu = %v (%v), want 0", s.CPUPercent, err)
	}
}

func TestCollectorReadsProcFixtures(t *testing.T) {
	c := NewCollector("test")
	c.ProcRoot = "testdata/proc"
	s, err := c.Sample()
	if err != nil {
		t.Fatal(err)
	}
	if s.MemoryTotal != 8000000*1024 || s.MemoryUsed != 2000000*1024 || s.Load1 != 0.5 || s.UptimeSec != 1000 || s.Version != "test" {
		t.Fatalf("sample = %+v", s)
	}
	// Frozen counters: no ticks elapsed between the two readings.
	if s.CPUPercent != 0 {
		t.Fatalf("cpu = %v", s.CPUPercent)
	}
	// /dev/fake does not exist, so statfs on "/" still works: the fixture
	// lists "/" as ext4 and the real root answers.
	if len(s.Disks) != 1 || s.Disks[0].Mount != "/" || s.Disks[0].Total == 0 || s.Disks[0].Used > s.Disks[0].Total {
		t.Fatalf("disks = %+v", s.Disks)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("a collected sample must pass the server's validation: %v", err)
	}
}

func TestCollectorRealHost(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("no /proc")
	}
	s, err := NewCollector("test").Sample()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("real sample invalid: %v (%+v)", err, s)
	}
	if s.MemoryTotal == 0 {
		t.Fatal("no memory reading")
	}
}

func TestCollectorMissingProcIsAnError(t *testing.T) {
	c := NewCollector("test")
	c.ProcRoot = "testdata/nope"
	if _, err := c.Sample(); err == nil {
		t.Fatal("unreadable /proc must be an error, not an empty sample")
	}
}
