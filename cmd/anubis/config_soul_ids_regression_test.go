package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// The documented config needs no ids. Standalone, every such monitor had the
// same empty ID, so only the last one was checked, and every restart stored
// and ran one more copy of each configured journey.
func TestStandaloneRunsEveryConfiguredMonitorOnce(t *testing.T) {
	t.Setenv("ANUBIS_DATA_DIR", "")
	dir := t.TempDir()
	path := filepath.Join(dir, "anubis.yaml")
	config := fmt.Sprintf(`
server: {host: 127.0.0.1, port: %d}
storage: {path: %q}
auth: {enabled: false}
security: {allow_private_targets: true}
souls:
  - {name: first, type: tcp, target: "127.0.0.1:1", weight: 1h, tcp: {}, enabled: true}
  - {name: second, type: tcp, target: "127.0.0.1:2", weight: 1h, tcp: {}, enabled: true}
  - {name: named, id: my-id, type: tcp, target: "127.0.0.1:3", weight: 1h, tcp: {}, enabled: true}
journeys:
  - {name: login, weight: 1h, enabled: true, steps: [{name: s, type: tcp, target: "127.0.0.1:1", tcp: {}}]}
`, freeLoopbackPort(t), filepath.Join(dir, "data"))
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var ids []map[string]string
	for start := 1; start <= 2; start++ {
		deps, err := BuildServerDependencies(ServerOptions{ConfigPath: path, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		deps.RESTServer = nil // no listener needed
		ctx, cancel := context.WithCancel(context.Background())
		srv := NewServer(deps)
		if err := srv.Start(ctx); err != nil {
			t.Fatal(err)
		}
		running := map[string]string{}
		for _, s := range deps.ProbeEngine.ListActiveSouls() {
			running[s.Name] = s.ID
		}
		if len(running) != 3 || running["named"] != "my-id" {
			t.Errorf("start %d: running monitors %v, want first, second and named (my-id)", start, running)
		}
		if n := len(deps.Journeys.exec.Running()); n != 1 {
			t.Errorf("start %d: %d copies of the journey are running, want 1", start, n)
		}
		ids = append(ids, running)
		cancel()
		if err := srv.Stop(context.Background()); err != nil {
			t.Log(err)
		}
	}
	if fmt.Sprint(ids[0]) != fmt.Sprint(ids[1]) {
		t.Errorf("IDs changed over a restart: %v, then %v", ids[0], ids[1])
	}
}
