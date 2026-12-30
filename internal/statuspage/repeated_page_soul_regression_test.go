package statuspage

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRepeatedPageSoul(t *testing.T) {
	run := func(x string) int {
		p := &core.StatusPage{}
		for _, id := range x {
			p.Souls = append(p.Souls, string(id))
		}
		data, err := NewHandler(&mockRepository{}).buildStatusPageData(p)
		if err != nil {
			t.Fatal(err)
		}
		return len(data.Souls)
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"ab", 2},
		{"aa", 1},
		{"aba", 2},
		{"", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
