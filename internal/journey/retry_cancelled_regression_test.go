package journey

import (
	"context"
	"errors"
	"testing"
)

func TestRetryCancelledBeforeStart(t *testing.T) {
	run := func(cancelFirst bool, attempts int) int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ready, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		calls := 0
		var err error
		go func() {
			defer close(done)
			close(ready)
			<-release
			err = retryWithBackoff(ctx, attempts, 0, func() error { calls++; return nil })
		}()
		<-ready
		if cancelFirst {
			cancel()
		}
		close(release)
		<-done
		if cancelFirst && calls == 0 && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if !cancelFirst && err != nil {
			t.Fatal(err)
		}
		return calls
	}
	for _, tc := range []struct {
		cancelFirst bool
		attempts    int
		want        int
	}{
		{false, 3, 1},
		{true, 3, 0},
		{true, 1, 0},
		{false, 1, 1},
	} {
		if got := run(tc.cancelFirst, tc.attempts); got != tc.want {
			t.Errorf("retryWithBackoff case %+v returned %v", tc, got)
		}
	}
}
