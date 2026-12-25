package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A running server holds the data directory, so `anubis backup create` asks it
// to write the backup through a Unix socket inside that directory. A backup
// holds every workspace's secrets; whoever can open the socket can already
// read the data directory, so this gives nobody new access and needs no
// network endpoint.
const (
	controlDir        = "control"
	controlSocket     = "anubis.sock"
	liveBackupTimeout = 10 * time.Minute
)

type liveBackupRequest struct {
	Compress       bool `json:"compress"`
	IncludeHistory bool `json:"include_history"`
}

type liveBackupResponse struct {
	File      string                `json:"file"` // name inside <data>/backups
	Version   string                `json:"version"`
	CreatedAt time.Time             `json:"created_at"`
	Metadata  backup.BackupMetadata `json:"metadata"`
}

func controlSocketPath(dataDir string) string {
	return filepath.Join(dataDir, controlDir, controlSocket)
}

// startControlSocket serves live backups until the returned function is called.
// The caller holds the data directory's lock, so a socket already there is a
// leftover of a dead process.
func startControlSocket(dataDir string, store backup.BackupStorage, inCluster bool, logger *slog.Logger) (func(), error) {
	mgr := backup.NewManager(store, dataDir, logger)
	if inCluster {
		mgr.UseClusterAccounts()
	}
	if err := mgr.Init(); err != nil {
		return nil, err
	}
	path := controlSocketPath(dataDir)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// #nosec G302 -- a directory needs the execute bit.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode().IsRegular() || info.IsDir() {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, err
	}

	var one sync.Mutex // a backup holds a copy of the data in memory
	mux := http.NewServeMux()
	mux.HandleFunc("POST /backup", func(w http.ResponseWriter, r *http.Request) {
		var req liveBackupRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		one.Lock()
		defer one.Unlock()
		created, file, err := mgr.Create(r.Context(), backupOptions(req.Compress, req.IncludeHistory))
		if err != nil {
			logger.Error("live backup failed", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(liveBackupResponse{
			File: filepath.Base(file), Version: created.Version,
			CreatedAt: created.CreatedAt, Metadata: created.Metadata,
		})
	})
	mux.HandleFunc("GET /souls", func(w http.ResponseWriter, r *http.Request) {
		db, ok := store.(*storage.CobaltDB)
		if !ok {
			http.Error(w, "not available", http.StatusNotImplemented)
			return
		}
		souls := []*core.Soul{}
		for _, id := range allWorkspaceIDs(r.Context(), db, logger, "export") {
			list, err := db.ListSouls(r.Context(), id, 0, 0)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			souls = append(souls, list...)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(souls)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("control socket stopped", "err", err)
		}
	}()
	return func() {
		// Let a backup that is being written finish before the store closes.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
	}, nil
}

func backupOptions(compress, includeHistory bool) backup.Options {
	return backup.Options{Compress: compress, IncludeJudgments: includeHistory, JudgmentDays: 7}
}

// controlClient talks to the server that holds dataDir.
func controlClient(dataDir string) *http.Client {
	return &http.Client{
		Timeout: liveBackupTimeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", controlSocketPath(dataDir))
		}},
	}
}

// requestLiveSouls reads every workspace's souls from the server that holds
// dataDir. Unlike the REST API it includes their secrets, as an export needs.
func requestLiveSouls(dataDir string) ([]*core.Soul, error) {
	client := controlClient(dataDir)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://anubis/souls", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the server is running but did not take the request (run this as root or the server's user): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("the running server is older than this command; restart it or stop it first")
	}
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("the server could not list its souls: %s", strings.TrimSpace(string(message)))
	}
	var souls []*core.Soul
	if err := json.NewDecoder(resp.Body).Decode(&souls); err != nil {
		return nil, fmt.Errorf("read the server's answer: %w", err)
	}
	return souls, nil
}

// requestLiveBackup has the server that holds dataDir write a backup.
func requestLiveBackup(dataDir string, req liveBackupRequest) (*backup.Backup, string, error) {
	client := controlClient(dataDir)
	defer client.CloseIdleConnections()
	body, err := json.Marshal(req)
	if err != nil {
		return nil, "", err
	}
	httpReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://anubis/backup", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, "", fmt.Errorf("the server is running but did not take the request (run this as root or the server's user; servers before 0.3.9 must be stopped first): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("the server could not create the backup: %s", strings.TrimSpace(string(message)))
	}
	var created liveBackupResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, "", fmt.Errorf("read the server's answer: %w", err)
	}
	return &backup.Backup{Version: created.Version, CreatedAt: created.CreatedAt, Metadata: created.Metadata},
		filepath.Join(dataDir, "backups", filepath.Base(created.File)), nil
}

// moveFile renames src to dest, or copies it when they are on different file
// systems. Like a rename it replaces dest, but never leaves half a file there.
func moveFile(src, dest string) error {
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".anubis-backup-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	in, err := os.Open(src) // #nosec G304 -- the backup just created
	if err != nil {
		return errors.Join(err, tmp.Close())
	}
	defer in.Close()
	_, err = io.Copy(tmp, in)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return err
	}
	return os.Remove(src)
}
