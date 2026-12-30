package agent

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testCancelledSamplePushSource struct {
	entered, release chan struct{}
	calls            int
}

func (s *testCancelledSamplePushSource) Sample() (core.AgentSample, error) {
	close(s.entered)
	<-s.release
	return core.AgentSample{}, nil
}
func (s *testCancelledSamplePushSource) RoundTrip(*http.Request) (*http.Response, error) {
	s.calls++
	return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
}

func TestCancelledSamplePush(t *testing.T) {
	run := func(mode string) int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture := &testCancelledSamplePushSource{entered: make(chan struct{}), release: make(chan struct{})}
		if mode == "before" {
			cancel()
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			Run(ctx, Options{Sampler: fixture, Client: &http.Client{Transport: fixture}, Endpoint: "https://fixture.invalid/", Interval: time.Second, Sleep: func(context.Context, time.Duration) { cancel() }})
		}()
		if mode != "before" {
			<-fixture.entered
			if mode != "active" {
				cancel()
			}
			if mode == "repeat" {
				cancel()
			}
			close(fixture.release)
		}
		<-done
		return fixture.calls
	}
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"active", 1},
		{"during", 0},
		{"before", 0},
		{"repeat", 0},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
