package main

import (
	"net"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func clusterConfig(bind, advertise string, join ...string) *core.Config {
	cfg := &core.Config{}
	cfg.Necropolis.Enabled = true
	cfg.Necropolis.Raft.BindAddr = bind
	cfg.Necropolis.Raft.AdvertiseAddr = advertise
	cfg.Necropolis.Raft.Join = join
	return cfg
}

func TestResolveAdvertiseAddrKeepsUsableAddresses(t *testing.T) {
	for _, tc := range []struct{ name, bind, advertise string }{
		{"configured name", "0.0.0.0:7946", "node-1:7946"},
		{"configured IP", "0.0.0.0:7946", "10.0.0.1:7946"},
		{"specific bind", "127.0.0.1:7946", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := clusterConfig(tc.bind, tc.advertise, "127.0.0.1:7946")
			detected, err := resolveAdvertiseAddr(cfg)
			if err != nil || detected != "" || cfg.Necropolis.Raft.AdvertiseAddr != tc.advertise {
				t.Fatalf("got %q, %v; advertise %q", detected, err, cfg.Necropolis.Raft.AdvertiseAddr)
			}
		})
	}
}

// Regression: the README's cluster commands bind 0.0.0.0, which was announced
// as it is, so every join was refused.
func TestResolveAdvertiseAddrDetectsForWildcardBind(t *testing.T) {
	for _, advertise := range []string{"", "0.0.0.0:7946", "[::]:7946"} {
		cfg := clusterConfig("0.0.0.0:7946", advertise, "127.0.0.1:7946")
		detected, err := resolveAdvertiseAddr(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if detected != "127.0.0.1:7946" || cfg.Necropolis.Raft.AdvertiseAddr != detected || cfg.Necropolis.AdvertiseAddr != detected {
			t.Errorf("advertise %q: detected %q, config %q", advertise, detected, cfg.Necropolis.Raft.AdvertiseAddr)
		}
	}
}

func TestResolveAdvertiseAddrBootstrap(t *testing.T) {
	detected, err := resolveAdvertiseAddr(clusterConfig("0.0.0.0:7946", ""))
	if err != nil {
		t.Fatal(err)
	}
	if detected == "" {
		t.Skip("this host has no routable address")
	}
	host, port, err := net.SplitHostPort(detected)
	if err != nil || port != "7946" || net.ParseIP(host) == nil || net.ParseIP(host).IsUnspecified() {
		t.Fatalf("detected %q", detected)
	}
}

func TestResolveAdvertiseAddrIgnoresStandalone(t *testing.T) {
	cfg := clusterConfig("0.0.0.0:7946", "")
	cfg.Necropolis.Enabled = false
	if detected, err := resolveAdvertiseAddr(cfg); err != nil || detected != "" {
		t.Fatalf("got %q, %v", detected, err)
	}
}

func TestAdvertiseAddrFromEnvironment(t *testing.T) {
	t.Setenv("ANUBIS_ADVERTISE_ADDR", "node-9:7946")
	cfg := &core.Config{}
	applyServerOptionOverrides(cfg, ServerOptions{Cluster: true, ClusterSet: true})
	if got := cfg.Necropolis.Raft.AdvertiseAddr; !strings.HasPrefix(got, "node-9") {
		t.Fatalf("advertise address %q", got)
	}
}
