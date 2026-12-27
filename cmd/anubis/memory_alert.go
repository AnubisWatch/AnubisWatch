package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/memory"
)

// watchMemory logs a shortage of memory and tells the channels that want to
// know about the server itself. It returns when ctx is done.
func watchMemory(ctx context.Context, logger *slog.Logger, deps *ServerDependencies, every time.Duration, usage func() core.NodeReport) {
	name := deps.Config.Necropolis.NodeName
	if name == "" {
		name, _ = os.Hostname()
	}
	alerts := deps.AlertManager.NewServerAlerts(name, deps.Config.Storage.Path)
	memory.Watch(ctx, logger, every, usage, alerts.Active(), func(low bool, now core.NodeReport) {
		need := fmt.Sprintf("the data needs %d of %d MB", now.UsedBytes>>20, now.LimitBytes>>20)
		message := "Enough memory again: " + need + "."
		if low {
			message = "Running low on memory: " + need + ". A server that runs out is stopped by the system, and its checks with it. " +
				"Give it more memory, or lower storage.timeseries.retention in the config file and restart."
		}
		alerts.Update(ctx, low, message)
	})
}
