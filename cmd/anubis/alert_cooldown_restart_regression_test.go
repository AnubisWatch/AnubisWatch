package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The record of a sent alert lived in memory only, so restarting a standalone
// server while a monitor was down sent the same alert again.
func TestAlertCooldownSurvivesRestart(t *testing.T) {
	const email, password = "admin@example.com", "TestPass1234!"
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
	client, _ := loginAsAdmin(t, first.baseURL, email, password)
	channelID := postJSON(t, client, first.baseURL+"/api/v1/channels", map[string]any{
		"name": "hook", "type": "webhook", "enabled": true, "config": map[string]any{"url": webhook.URL},
	})
	postJSON(t, client, first.baseURL+"/api/v1/rules", map[string]any{
		"name": "down", "enabled": true, "scope": map[string]any{"type": "all"}, "channels": []string{channelID},
		"conditions": []map[string]any{{"type": "consecutive_failures", "threshold": 1}}, "cooldown": "1h",
	})
	soulID := postJSON(t, client, first.baseURL+"/api/v1/souls", map[string]any{
		"name": "down", "type": "tcp", "target": "127.0.0.1:9", "weight": "1s", "timeout": "1s",
	})
	waitFor(t, 10*time.Second, "the alert before the restart", func() bool { return sent.count() > 0 })
	first.stop(t)
	before := sent.count()

	second := bootAuthServer(t, configPath, port)
	defer second.stop(t)
	restarted := time.Now()
	waitFor(t, 15*time.Second, "failing checks after the restart", func() bool {
		judgments, err := second.deps.Store.ListJudgmentsNoCtx(soulID, restarted, time.Now(), 10)
		return err == nil && len(judgments) >= 3
	})
	if got := sent.count(); got != before {
		t.Errorf("the restart sent %d more alerts inside the cooldown", got-before)
	}
}
