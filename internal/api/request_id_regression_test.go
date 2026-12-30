package api

import (
	"strings"
	"testing"
)

func TestRequestIDIsWholeAndUnique(t *testing.T) {
	first, second := generateRequestID(), generateRequestID()
	if strings.HasSuffix(first, "-") {
		t.Fatalf("generateRequestID truncated at hyphen: %q", first)
	}
	if first == second {
		t.Fatalf("expected unique request IDs, both were %q", first)
	}
}
