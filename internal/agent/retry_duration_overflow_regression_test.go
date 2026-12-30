package agent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testRetrySecondsTransport string

func (v testRetrySecondsTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{string(v)}}, Body: http.NoBody}, nil
}

func TestRetryDurationOverflow(t *testing.T) {
	run := func(seconds string) time.Duration {
		client := &http.Client{Transport: testRetrySecondsTransport(seconds)}
		err := Push(context.Background(), client, "https://fixture.invalid/", core.AgentSample{})
		var pe *PushError
		if !errors.As(err, &pe) {
			t.Fatal(err)
		}
		return pe.Retry
	}
	for _, tc := range []struct {
		seconds string
		want    time.Duration
	}{
		{"30", 30 * time.Second},
		{"9223372037", time.Duration(1<<63 - 1)},
		{"9223372036", 9223372036 * time.Second},
		{"-1", time.Duration(0)},
	} {
		if got := run(tc.seconds); got != tc.want {
			t.Errorf("Push case %+v returned %v", tc, got)
		}
	}
}
