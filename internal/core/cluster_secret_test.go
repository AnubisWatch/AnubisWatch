package core

import (
	"strings"
	"testing"
)

// K9: without a cluster secret, anyone who can reach the Raft port could forge
// cluster traffic.
// Clustering must refuse to start rather than run unauthenticated.
func TestValidate_ClusterSecretRequiredWhenClusteringEnabled(t *testing.T) {
	tests := []struct {
		name      string
		necro     NecropolisConfig
		wantError bool
	}{
		{
			name:      "cluster without a secret is rejected",
			necro:     NecropolisConfig{Enabled: true, Discovery: DiscoveryConfig{Mode: "mdns"}},
			wantError: true,
		},
		{
			name:      "whitespace-only secret is rejected",
			necro:     NecropolisConfig{Enabled: true, ClusterSecret: "   ", Discovery: DiscoveryConfig{Mode: "gossip"}},
			wantError: true,
		},
		{
			name:      "cluster with a secret is accepted",
			necro:     NecropolisConfig{Enabled: true, ClusterSecret: "shared-secret", Discovery: DiscoveryConfig{Mode: "mdns"}},
			wantError: false,
		},
		{
			name:      "manual mode allows a cluster without a secret",
			necro:     NecropolisConfig{Enabled: true, Discovery: DiscoveryConfig{Mode: "manual"}},
			wantError: false,
		},
		{
			name:      "unset mode requires a secret",
			necro:     NecropolisConfig{Enabled: true},
			wantError: true,
		},
		{
			name:      "single node needs no secret",
			necro:     NecropolisConfig{Enabled: true, SingleNode: true, Discovery: DiscoveryConfig{Mode: "mdns"}},
			wantError: false,
		},
		{
			name:      "clustering disabled needs no secret",
			necro:     NecropolisConfig{Enabled: false, Discovery: DiscoveryConfig{Mode: "mdns"}},
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c Config
			c.Necropolis = tt.necro

			err := c.validate()
			gotSecretError := err != nil && strings.Contains(err.Error(), "cluster_secret")

			if tt.wantError && !gotSecretError {
				t.Fatalf("expected a cluster_secret validation error, got %v", err)
			}
			if !tt.wantError && gotSecretError {
				t.Fatalf("unexpected cluster_secret validation error: %v", err)
			}
		})
	}
}
