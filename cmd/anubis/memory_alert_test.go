package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
)

// A server that runs low on memory tells its channel, and tells it again when
// that is over.
func TestWatchMemoryTellsTheChannel(t *testing.T) {
	deps, messages := serverAlertChannel(t)
	used := []uint64{600, 100}
	for i, want := range []string{"Running low on memory: the data needs 600 of 768 MB", "Enough memory again: the data needs 100 of 768 MB"} {
		expectServerAlert(t, messages, want, func(ctx context.Context) {
			watchMemory(ctx, deps.Logger, deps, time.Millisecond, func() core.NodeReport {
				return core.NodeReport{UsedBytes: used[i] << 20, LimitBytes: 768 << 20}
			})
		})
	}
}

// The same for the disk with the data, beside a shortage of memory. A little
// more space than the limit is not the end of it: the reading goes up and down.
func TestWatchDiskTellsTheChannel(t *testing.T) {
	deps, messages := serverAlertChannel(t)
	free := uint64(900)
	watch := func(ctx context.Context) {
		watchDisk(ctx, deps.Logger, deps, time.Millisecond, func() {}, func() core.NodeReport {
			return core.NodeReport{UsedBytes: 1, LimitBytes: 100, DiskFreeBytes: free << 20, DiskTotalBytes: 40 << 30}
		})
	}
	expectServerAlert(t, messages, "Running low on disk space: 900 of 40960 MB are free", watch)

	free = 1100
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	watch(ctx)
	if len(messages) != 0 {
		t.Fatalf("message at the edge: %s", <-messages)
	}
	free = 2000
	expectServerAlert(t, messages, "Enough disk space again: 2000 of 40960 MB are free", watch)
}

func serverAlertChannel(t *testing.T) (*ServerDependencies, chan string) {
	t.Helper()
	if err := probe.ConfigureDefaultValidator(true, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = probe.ConfigureDefaultValidator(false, nil) })
	messages := make(chan string, 10)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		messages <- string(body)
	}))
	t.Cleanup(hook.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &core.Config{}
	cfg.Necropolis.NodeName = "one"
	cfg.Storage.Path = t.TempDir()
	deps := &ServerDependencies{Config: cfg, Logger: logger, AlertManager: alert.NewManager(nil, logger)}
	if err := deps.AlertManager.RegisterChannel(&core.AlertChannel{ID: "c", Name: "c", Type: core.ChannelWebHook, Enabled: true,
		ServerAlerts: true, Config: map[string]any{"url": hook.URL}}); err != nil {
		t.Fatal(err)
	}

	return deps, messages
}

// expectServerAlert runs watch until the one message that is wanted arrived.
func expectServerAlert(t *testing.T, messages chan string, want string, watch func(ctx context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); watch(ctx) }()
	select {
	case got := <-messages:
		if !strings.Contains(got, want) || !strings.Contains(got, "AnubisWatch server one") {
			t.Errorf("message %s, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Errorf("no message %q", want)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
	if len(messages) != 0 {
		t.Fatalf("%d more messages", len(messages))
	}
}
