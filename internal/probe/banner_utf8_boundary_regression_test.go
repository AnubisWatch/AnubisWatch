package probe

import "testing"

func TestBannerUtf8Boundary(t *testing.T) {
	run := func(n int) string { return truncateString("ab€xyz", n) }
	for _, tc := range []struct {
		input int
		want  string
	}{
		{2, "ab..."},
		{3, "ab..."},
		{4, "ab..."},
		{5, "ab€..."},
		{8, "ab€xyz"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
