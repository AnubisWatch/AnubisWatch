package storage

import (
	"testing"
)

func TestStorageCategorySegment(t *testing.T) {
	run := categorizeKey
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"/souls/workspace1/soul-1", "souls"},
		{"/workspace/judgments/souls/1", "judgments"},
		{"w/judgments/api/123/id", "judgments"},
		{"w/judgments/souls/123/id", "judgments"},
		{"w/ts/judgments/hour/1", "timeseries"},
		{"w/alerts/channels/x", "alerts"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
