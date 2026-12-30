package cluster

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestOrderedBatchShutdown(t *testing.T) {
	run := func(mode string) string {
		var result string
		synctest.Test(t, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var mu sync.Mutex
			b := NewBatcher(func(cmd core.FSMCommand, _ time.Duration) (uint64, uint64, error) {
				var batch []core.FSMCommand
				if err := json.Unmarshal(cmd.Value, &batch); err != nil {
					return 0, 0, err
				}
				k := batch[0].Key
				if k == "a" {
					close(entered)
					<-release
				}
				mu.Lock()
				result += k
				mu.Unlock()
				return 1, 1, nil
			}, time.Hour, newTestLogger())
			b.maxCommands = 1
			for _, k := range []string{"a", "b"} {
				b.Enqueue(core.FSMCommand{Key: k, Op: core.FSMSet})
			}
			done := make(chan struct{})
			go func() { defer close(done); b.Stop(context.Background()) }()
			<-entered
			if mode != "single" {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if mode == "cancel" {
					cancel()
				}
				go b.Stop(ctx)
				if mode == "three" {
					go b.Stop(ctx)
				}
				synctest.Wait()
			}
			close(release)
			<-done
			synctest.Wait()
		})
		return result
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"single", "ab"},
		{"two", "ab"},
		{"three", "ab"},
		{"cancel", "ab"},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
