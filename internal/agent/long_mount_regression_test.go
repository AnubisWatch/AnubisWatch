package agent

import (
	"strings"
	"testing"
)

func TestLongMountOptions(t *testing.T) {
	run := func(n int) int {
		text := "overlay / overlay lowerdir=" + strings.Repeat("x", n) + "\n/dev/sda /data ext4 rw 0 0\n"
		return len(ParseMounts(text))
	}
	for _, tc := range []struct {
		n    int
		want int
	}{
		{10, 1},
		{65536, 1},
		{131072, 1},
		{0, 1},
	} {
		if got := run(tc.n); got != tc.want {
			t.Errorf("ParseMounts case %+v returned %v", tc, got)
		}
	}
}
