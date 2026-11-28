package agent

import "testing"

func TestParseCPUStatAndPercent(t *testing.T) {
	a, err := ParseCPUStat("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 1 1 1 1 1 1 1 1 1\n")
	if err != nil || a.Idle != 850 || a.Total != 1000 {
		t.Fatalf("a = %+v, %v", a, err)
	}
	// 100 ticks later: 40 busy, 60 idle.
	b := CPUTimes{Idle: a.Idle + 60, Total: a.Total + 100}
	if got := CPUPercent(a, b); got != 40 {
		t.Fatalf("percent = %v, want 40", got)
	}
	if got := CPUPercent(b, a); got != 0 {
		t.Fatalf("counters going backwards must give 0, got %v", got)
	}
	if got := CPUPercent(a, a); got != 0 {
		t.Fatalf("no ticks elapsed must give 0, got %v", got)
	}
	if _, err := ParseCPUStat("intr 1 2 3\n"); err == nil {
		t.Fatal("missing cpu line must be an error")
	}
	if _, err := ParseCPUStat("cpu  1 x 3 4 5\n"); err == nil {
		t.Fatal("garbage field must be an error")
	}
}

func TestParseMeminfo(t *testing.T) {
	m, err := ParseMeminfo("MemTotal:       16000000 kB\nMemFree: 1000000 kB\nMemAvailable:   10000000 kB\nBuffers: 5 kB\nSwapTotal: 2000000 kB\nSwapFree: 1500000 kB\n")
	if err != nil {
		t.Fatal(err)
	}
	if m.Total != 16000000*1024 || m.Used != 6000000*1024 || m.SwapTotal != 2000000*1024 || m.SwapUsed != 500000*1024 {
		t.Fatalf("meminfo = %+v", m)
	}
	// Old kernel without MemAvailable.
	old, err := ParseMeminfo("MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 100 kB\nCached: 300 kB\n")
	if err != nil || old.Used != 500*1024 {
		t.Fatalf("fallback = %+v, %v", old, err)
	}
	if _, err := ParseMeminfo("MemFree: 1 kB\n"); err == nil {
		t.Fatal("no MemTotal must be an error")
	}
	// available above total must not underflow.
	odd, _ := ParseMeminfo("MemTotal: 10 kB\nMemAvailable: 20 kB\n")
	if odd.Used != 0 {
		t.Fatalf("Used = %d", odd.Used)
	}
}

func TestParseLoadavgAndUptime(t *testing.T) {
	l1, l5, l15, err := ParseLoadavg("0.52 0.40 0.31 1/234 5678\n")
	if err != nil || l1 != 0.52 || l5 != 0.40 || l15 != 0.31 {
		t.Fatalf("load = %v %v %v %v", l1, l5, l15, err)
	}
	if _, _, _, err := ParseLoadavg("0.1 x 0.3"); err == nil {
		t.Fatal("bad load must be an error")
	}
	if _, _, _, err := ParseLoadavg("0.1"); err == nil {
		t.Fatal("short load must be an error")
	}
	if u, err := ParseUptime("12345.67 99999.00\n"); err != nil || u != 12345 {
		t.Fatalf("uptime = %d, %v", u, err)
	}
	if _, err := ParseUptime(""); err == nil {
		t.Fatal("empty uptime must be an error")
	}
}

func TestParseMountsKeepsOnlyRealDisks(t *testing.T) {
	text := `sysfs /sys sysfs rw 0 0
proc /proc proc rw 0 0
/dev/nvme0n1p2 / ext4 rw,relatime 0 0
tmpfs /run tmpfs rw 0 0
overlay /var/lib/docker/overlay2/x/merged overlay rw 0 0
/dev/nvme0n1p2 /var/lib/docker/volumes/v ext4 rw 0 0
/dev/sdb1 /mnt/my\040data xfs rw 0 0
nas:/export /srv/nas nfs4 rw 0 0
/dev/nvme0n1p1 /boot/efi vfat rw 0 0
`
	got := ParseMounts(text)
	want := []Mount{
		{"/dev/nvme0n1p2", "/", "ext4"},
		{"/dev/sdb1", "/mnt/my data", "xfs"},
		{"nas:/export", "/srv/nas", "nfs4"},
		{"/dev/nvme0n1p1", "/boot/efi", "vfat"},
	}
	if len(got) != len(want) {
		t.Fatalf("mounts = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("mount %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
