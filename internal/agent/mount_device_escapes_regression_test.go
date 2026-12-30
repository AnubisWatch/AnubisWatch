package agent

import "testing"

func TestMountDeviceEscapes(t *testing.T) {
	run := func(device string) string {
		ms := ParseMounts(device + " /mnt nfs4 rw 0 0\n")
		if len(ms) != 1 {
			t.Fatal(ms)
		}
		return ms[0].Device
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"nas:/data", "nas:/data"},
		{"nas:/my\\040data", "nas:/my data"},
		{"nas:/a\\011b", "nas:/a\tb"},
		{"nas:/a\\134b", "nas:/a\\b"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
