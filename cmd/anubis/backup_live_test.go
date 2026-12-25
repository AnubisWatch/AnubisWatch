//go:build !windows

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// shortTempDir stays below the length limit of Unix socket paths.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "anb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestLiveBackupRestoresElsewhere(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := shortTempDir(t)
	store, err := storage.NewEngine(core.StorageConfig{Path: dir}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	soul := &core.Soul{ID: "s1", Name: "Live", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"}
	if err := store.SaveSoul(ctx, soul); err != nil {
		t.Fatal(err)
	}

	// A killed server leaves its socket behind.
	for range 2 {
		stop, err := startControlSocket(dir, store, false, logger)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
	}
	if info, err := os.Stat(filepath.Join(dir, controlDir)); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("control directory: %v, %v", info, err)
	}

	created, path, err := requestLiveBackup(dir, liveBackupRequest{Compress: true})
	if err != nil {
		t.Fatal(err)
	}
	if created.Metadata.Souls != 1 || filepath.Dir(path) != filepath.Join(dir, "backups") {
		t.Fatalf("souls %d, path %s", created.Metadata.Souls, path)
	}

	fresh := t.TempDir()
	target, err := storage.NewEngine(core.StorageConfig{Path: fresh}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	opts := backup.DefaultRestoreOptions()
	opts.AllowUnauthenticated = true // another machine has no backup key
	if err := backup.NewManager(nil, fresh, logger).Restore(ctx, target, path, opts); err != nil {
		t.Fatal(err)
	}
	if got, err := target.GetSoul(ctx, "default", "s1"); err != nil || got.Name != "Live" {
		t.Fatalf("restored soul %+v, %v", got, err)
	}
}

func TestLiveBackupWithoutSocketExplains(t *testing.T) {
	_, _, err := requestLiveBackup(shortTempDir(t), liveBackupRequest{})
	if err == nil || !strings.Contains(err.Error(), "must be stopped") {
		t.Fatalf("error %v", err)
	}
}

func TestControlSocketKeepsForeignFile(t *testing.T) {
	dir := shortTempDir(t)
	path := controlSocketPath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startControlSocket(dir, nil, false, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Fatal("a regular file was replaced")
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Error("the file was changed")
	}
}
