package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The documentation told operators to list the other nodes in
// discovery.seeds, which nothing reads: every node became the leader of its
// own cluster, without a word in the log.
func TestUnusedClusterSeedsAreReported(t *testing.T) {
	for _, tc := range []struct {
		name  string
		seeds []string
		want  bool
	}{
		{"seeds", []string{"10.0.0.1:7946"}, true},
		{"control: no seeds", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			cfg := core.GenerateDefaultConfig()
			cfg.Necropolis.Enabled = true
			cfg.Necropolis.Discovery.Seeds = tc.seeds
			warnUnimplementedConfig(cfg, slog.New(slog.NewTextHandler(&logs, nil)))
			if got := strings.Contains(logs.String(), "necropolis.raft.join"); got != tc.want {
				t.Errorf("warned = %v, want %v; log: %s", got, tc.want, &logs)
			}
		})
	}
}
