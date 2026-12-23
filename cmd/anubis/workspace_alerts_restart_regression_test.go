package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Alert channels and rules were loaded only for the default workspace when the
// server started, so every other workspace stopped alerting after a restart.
func TestWorkspaceAlertsSurviveRestart(t *testing.T) {
	const (
		email, password = "admin@example.com", "TestPass1234!"
		workspaceID     = "second-workspace"
	)
	sent := newNotificationLog()
	webhook := httptest.NewServer(http.HandlerFunc(sent.handle))
	defer webhook.Close()

	port := freeLoopbackPort(t)
	configPath := writeServerConfig(t, filepath.Join(t.TempDir(), "data"), port, email, password)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("{"), []byte(`{"security": {"allow_private_targets": true},`), 1)
	if err := os.WriteFile(configPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	first := bootAuthServer(t, configPath, port)
	client, adminID := loginAsAdmin(t, first.baseURL, email, password)
	if err := first.deps.Store.SaveWorkspaceNoCtx(&core.Workspace{
		ID: workspaceID, Name: "Second", Slug: "second", OwnerID: adminID,
		Status: core.WorkspaceActive, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if code := switchWorkspace(t, client, first.baseURL, workspaceID); code != http.StatusOK {
		t.Fatalf("switch workspace: %d", code)
	}
	channelID := postJSON(t, client, first.baseURL+"/api/v1/channels", map[string]any{
		"name": "second-webhook", "type": "webhook", "enabled": true, "config": map[string]any{"url": webhook.URL},
	})
	postJSON(t, client, first.baseURL+"/api/v1/rules", map[string]any{
		"name": "second-rule", "enabled": true, "scope": map[string]any{"type": "all"}, "channels": []string{channelID},
		"conditions": []map[string]any{{"type": "failure_rate"}}, "cooldown": "1ms",
	})
	postJSON(t, client, first.baseURL+"/api/v1/souls", map[string]any{
		"name": "second-soul", "type": "tcp", "target": "127.0.0.1:9", "weight": "1s", "timeout": "1s",
	})
	waitFor(t, 10*time.Second, "an alert before the restart", func() bool { return sent.count() > 0 })
	first.stop(t)

	before := sent.count()
	second := bootAuthServer(t, configPath, port)
	defer second.stop(t)
	waitFor(t, 10*time.Second, "an alert after the restart", func() bool { return sent.count() > before })
}
