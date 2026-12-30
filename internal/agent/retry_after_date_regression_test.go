package agent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRetryAfterDate(t *testing.T) {
	run := func(sec int) time.Duration {
		var got time.Duration
		synctest.Test(t, func(t *testing.T) {
			header := time.Now().Add(time.Duration(sec) * time.Second).UTC().Format(http.TimeFormat)
			if sec == 10 {
				header = "10"
			}
			c := &http.Client{Transport: testRetrySecondsTransport(header)}
			err := Push(context.Background(), c, "https://fixture.invalid/", core.AgentSample{})
			var pe *PushError
			if !errors.As(err, &pe) {
				t.Fatal(err)
			}
			got = pe.Retry
		})
		return got
	}
	for _, tc := range []struct {
		input int
		want  time.Duration
	}{
		{10, 10 * time.Second},
		{30, 30 * time.Second},
		{0, 0},
		{-1, 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
