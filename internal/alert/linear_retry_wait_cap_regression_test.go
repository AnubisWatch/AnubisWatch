package alert

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testLinearRetryWaitCapSource struct{ calls int }

func (*testLinearRetryWaitCapSource) Validate(map[string]any) error { return nil }
func (d *testLinearRetryWaitCapSource) Send(context.Context, *core.AlertEvent, *core.AlertChannel) error {
	d.calls++
	if d.calls == 1 {
		return errors.New("retry")
	}
	return nil
}

func TestLinearRetryWaitCap(t *testing.T) {
	run := func(wait time.Duration) time.Duration {
		var elapsed time.Duration
		synctest.Test(t, func(t *testing.T) {
			m := NewManager(nil, newTestLogger())
			d := &testLinearRetryWaitCapSource{}
			m.dispatchers[core.ChannelWebHook] = d
			m.channels["c"] = &core.AlertChannel{ID: "c", Type: core.ChannelWebHook, Enabled: true, RetryPolicy: core.RetryPolicyConfig{Backoff: "linear", MaxRetries: 2, InitialWait: core.Duration{Duration: wait}, MaxWait: core.Duration{Duration: time.Second}}}
			start := time.Now()
			if err := m.TestChannel(context.Background(), "c", "default"); err != nil {
				t.Fatal(err)
			}
			elapsed = time.Since(start)
		})
		return elapsed
	}
	for _, tc := range []struct {
		input time.Duration
		want  time.Duration
	}{
		{time.Millisecond, time.Millisecond},
		{2 * time.Second, time.Second},
		{time.Second, time.Second},
		{time.Hour, time.Second},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
