package journey

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestCookieHeaderCase(t *testing.T) {
	headers := map[string]string{"set-cookie": "session=abc; Path=/"}
	if got := (&Executor{}).extractFromCookie(headers, core.ExtractionRule{Path: "session"}); got != "abc" {
		t.Fatalf("cookie = %q, want abc", got)
	}
}
