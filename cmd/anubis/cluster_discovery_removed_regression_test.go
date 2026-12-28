package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Automatic node discovery was removed. A config file that still names it has
// to start, and a cluster without a secret still must not: the discovery layer
// was what refused one that was only turned on by a flag.
func TestClusterWithoutDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, mode, secret, refused string
		flag, warned                bool
	}{
		{name: "old default with a secret", mode: "mdns", secret: "shared-secret-0123456789", warned: true},
		{name: "no mode with a secret", secret: "shared-secret-0123456789"},
		{name: "manual without a secret", mode: "manual"},
		{name: "no secret", refused: "cluster_secret"},
		{name: "no secret, cluster turned on by a flag", flag: true, refused: "cluster_secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANUBIS_CLUSTER_SECRET", "")
			dir := t.TempDir()
			data, err := json.Marshal(map[string]any{
				"server":  map[string]any{"host": "127.0.0.1", "port": 18443},
				"storage": map[string]any{"path": filepath.Join(dir, "data")},
				"auth":    map[string]any{"type": "local", "local": map[string]any{"admin_email": "a@fixture.test", "admin_password": "Fixture!Password123"}},
				"necropolis": map[string]any{
					"enabled": !tc.flag, "node_name": "n1", "bind_addr": "127.0.0.1:0", "cluster_secret": tc.secret,
					"discovery": map[string]any{"mode": tc.mode}, "raft": map[string]any{"node_id": "n1", "bootstrap": true},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "anubis.json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			deps, err := BuildServerDependencies(ServerOptions{ConfigPath: path, Cluster: tc.flag, ClusterSet: tc.flag, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
			if err == nil {
				defer deps.Store.Close()
			}
			if tc.refused == "" && err != nil || tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused)) {
				t.Errorf("error = %v, want %q", err, tc.refused)
			}
			if got := strings.Contains(logs.String(), "automatic node discovery was removed"); got != tc.warned {
				t.Errorf("warned = %v, want %v", got, tc.warned)
			}
		})
	}
}
