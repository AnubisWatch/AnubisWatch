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
	if err := probe.ConfigureDefaultValidator(true, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = probe.ConfigureDefaultValidator(false, nil) })
	messages := make(chan string, 10)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		messages <- string(body)
	}))
	defer hook.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &core.Config{}
	cfg.Necropolis.NodeName = "one"
	cfg.Storage.Path = t.TempDir()
	deps := &ServerDependencies{Config: cfg, Logger: logger, AlertManager: alert.NewManager(nil, logger)}
	if err := deps.AlertManager.RegisterChannel(&core.AlertChannel{ID: "c", Name: "c", Type: core.ChannelWebHook, Enabled: true,
		ServerAlerts: true, Config: map[string]any{"url": hook.URL}}); err != nil {
		t.Fatal(err)
	}

	used := []uint64{600, 100}
	for i, want := range []string{"Running low on memory: the data needs 600 of 768 MB", "Enough memory again: the data needs 100 of 768 MB"} {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchMemory(ctx, logger, deps, time.Millisecond, func() core.NodeReport {
				return core.NodeReport{UsedBytes: used[i] << 20, LimitBytes: 768 << 20}
			})
		}()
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
	}
	if len(messages) != 0 {
		t.Fatalf("%d more messages", len(messages))
	}
}
