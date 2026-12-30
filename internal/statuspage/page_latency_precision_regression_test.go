package statuspage

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testPageLatencyPrecisionSource struct {
	mockRepository
	delay time.Duration
}

func (r *testPageLatencyPrecisionSource) GetSoulJudgments(string, int) ([]core.Judgment, error) {
	return []core.Judgment{{ID: "j", Status: core.SoulAlive, Duration: r.delay}}, nil
}

func TestPageLatencyPrecision(t *testing.T) {
	run := func(x int) float64 {
		h := NewHandler(&testPageLatencyPrecisionSource{delay: time.Duration(x) * time.Microsecond})
		d, err := h.buildStatusPageData(&core.StatusPage{Souls: []string{"s"}})
		if err != nil {
			t.Fatal(err)
		}
		return d.Souls[0].ResponseTime
	}
	for _, tc := range []struct {
		input int
		want  float64
	}{
		{1000, 1},
		{500, 0.5},
		{1500, 1.5},
		{0, 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
