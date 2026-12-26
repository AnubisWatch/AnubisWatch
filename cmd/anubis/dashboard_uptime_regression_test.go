package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A dashboard counted the newest 100 checks of each monitor: with a check a
// minute, a day with 20 hours of outage read as 100% up.
func TestDashboardUptimeCountsTheWholePeriod(t *testing.T) {
	const email, password = "admin@example.com", "ClusterPass1234!"
	t.Setenv("ANUBIS_DATA_DIR", "")
	dir, port := t.TempDir(), freeLoopbackPort(t)
	config, err := json.Marshal(map[string]any{
		"storage":    map[string]any{"path": filepath.ToSlash(filepath.Join(dir, "data"))},
		"server":     map[string]any{"host": "127.0.0.1", "port": port},
		"auth":       map[string]any{"type": "local", "local": map[string]any{"admin_email": email, "admin_password": password}},
		"necropolis": map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "anubis.json")
	if err := os.WriteFile(path, config, 0o600); err != nil {
		t.Fatal(err)
	}
	deps, err := BuildServerDependencies(ServerOptions{ConfigPath: path, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(deps)
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Stop(context.Background()) }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitForHTTP(t, base)
	client, _ := loginAsAdmin(t, base, email, password)
	soul := postJSON(t, client, base+"/api/v1/souls", map[string]any{"name": "Shop", "type": "tcp", "target": "127.0.0.1:9", "enabled": false, "weight": "60s", "timeout": "1s"})
	dashboard := postJSON(t, client, base+"/api/v1/dashboards", map[string]any{"name": "Team"})

	// 150 failed checks, then 150 good ones, within the last ten hours.
	begin := time.Now().UTC().Add(-10 * time.Hour)
	for i := 0; i < 300; i++ {
		status := core.SoulDead
		if i >= 150 {
			status = core.SoulAlive
		}
		if err := deps.Store.SaveJudgment(context.Background(), &core.Judgment{
			ID: core.GenerateID(), SoulID: soul, WorkspaceID: "default", Status: status,
			Timestamp: begin.Add(time.Duration(i) * 2 * time.Minute), Duration: 50 * time.Millisecond,
		}); err != nil {
			t.Fatal(err)
		}
	}

	query := func(body string, out any) {
		t.Helper()
		resp, err := client.Post(base+"/api/v1/dashboards/"+dashboard+"/query", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s answered %d", body, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	var stats struct{ Checks, Failures, Uptime float64 }
	query(`{"source":"stats","metric":"uptime","time_range":"24h"}`, &stats)
	if stats.Checks != 300 || stats.Failures != 150 || stats.Uptime != 50 {
		t.Errorf("stats = %+v, want 300 checks, 150 failures, 50%%", stats)
	}
	var points []struct{ Count, Failed int }
	query(`{"source":"judgments","metric":"count","time_range":"24h"}`, &points)
	checks, failed := 0, 0
	for _, p := range points {
		checks += p.Count
		failed += p.Failed
	}
	if checks != 300 || failed != 150 {
		t.Errorf("chart holds %d checks, %d failed; want 300 and 150", checks, failed)
	}
}
