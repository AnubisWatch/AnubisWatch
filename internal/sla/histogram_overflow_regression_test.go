package sla

import (
	"math"
	"testing"
)

func TestHistogramOverflowClamps(t *testing.T) {
	var h histogram
	h.add(math.MaxFloat64, 1)
	h.add(math.Inf(1), 1)
	if got := h.counts[histBuckets-1]; got != 2 {
		t.Fatalf("last bucket = %d, want 2", got)
	}
}
