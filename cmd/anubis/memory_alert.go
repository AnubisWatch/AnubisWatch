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
	alerts := deps.AlertManager.NewServerAlerts(serverName(deps), deps.Config.Storage.Path, "")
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

func serverName(deps *ServerDependencies) string {
	if name := deps.Config.Necropolis.NodeName; name != "" {
		return name
	}
	name, _ := os.Hostname()
	return name
}

// watchDisk does the same for the disk that holds the data: when it is full,
// check results and changes can no longer be saved. read takes a new reading,
// usage returns it.
func watchDisk(ctx context.Context, logger *slog.Logger, deps *ServerDependencies, every time.Duration, read func(), usage func() core.NodeReport) {
	alerts := deps.AlertManager.NewServerAlerts(serverName(deps), deps.Config.Storage.Path, "disk")
	low, logged := alerts.Active(), false
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		read()
		now := usage()
		if now.DiskLow() {
			low = true
		} else if now.DiskClear() {
			low = false
		}
		space := fmt.Sprintf("%d of %d MB are free where this server keeps its data", now.DiskFreeBytes>>20, now.DiskTotalBytes>>20)
		message := "Enough disk space again: " + space + "."
		if low {
			message = "Running low on disk space: " + space + ". When the disk is full, check results and changes are no longer saved. " +
				"Free some space or give it a larger disk."
		}
		if low != logged {
			logged = low
			if low {
				logger.Warn("running low on disk space: check results and changes cannot be saved on a full disk",
					"path", deps.Config.Storage.Path, "free_bytes", now.DiskFreeBytes, "total_bytes", now.DiskTotalBytes)
			} else {
				logger.Info("no longer low on disk space", "free_bytes", now.DiskFreeBytes)
			}
		}
		if now.DiskTotalBytes > 0 {
			alerts.Update(ctx, low, message)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
