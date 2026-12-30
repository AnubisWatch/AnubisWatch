package agent

import (
	"context"
	"net/http"
	"testing"
	"time"
)

type testCancelledPushRetrySource struct {
	entered, release chan struct{}
	ok               bool
}

func (s *testCancelledPushRetrySource) RoundTrip(*http.Request) (*http.Response, error) {
	close(s.entered)
	<-s.release
	code := 500
	if s.ok {
		code = 200
	}
	return &http.Response{StatusCode: code, Body: http.NoBody}, nil
}

func TestCancelledPushRetry(t *testing.T) {
	run := func(mode string) int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture := &testCancelledPushRetrySource{entered: make(chan struct{}), release: make(chan struct{}), ok: mode == "success" || mode == "active"}
		done := make(chan struct{})
		sleeps := 0
		go func() {
			defer close(done)
			Run(ctx, Options{Sampler: &scriptedSampler{}, Client: &http.Client{Transport: fixture}, Endpoint: "https://fixture.invalid/", Interval: time.Second, Sleep: func(context.Context, time.Duration) { sleeps++; cancel() }})
		}()
		<-fixture.entered
		if mode != "active" && mode != "retry" {
			cancel()
		}
		close(fixture.release)
		<-done
		return sleeps
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"retry", 1},
		{"cancel", 0},
		{"success", 0},
		{"active", 1},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
