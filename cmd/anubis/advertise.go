package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// resolveAdvertiseAddr makes sure a cluster node announces an address its peers
// can dial. A node that binds every interface (0.0.0.0, the default) used to
// announce exactly that: joining nodes were refused, and a bootstrap node
// started but could not be reached by the followers that had to forward to it.
//
// A configured address that can be dialed is kept. Otherwise a specific bind
// address is announced as it is, and for a wildcard bind the address this host
// uses to reach the join target (or its default route) is announced.
// It returns the detected address, or "" when nothing was detected.
func resolveAdvertiseAddr(cfg *core.Config) (string, error) {
	n := &cfg.Necropolis
	if !n.Enabled {
		return "", nil
	}
	if dialableHostPort(n.Raft.AdvertiseAddr) {
		return "", nil
	}
	host, port, err := net.SplitHostPort(n.Raft.BindAddr)
	if err != nil {
		return "", nil // an invalid bind address is reported by the transport
	}
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return "", nil // a specific bind address is announced as it is
	}

	targets := append([]string(nil), n.Raft.Join...)
	for _, peer := range n.Raft.Peers {
		targets = append(targets, peer.Address)
	}
	ip := detectOutboundIP(targets)
	if ip == nil {
		if len(n.Raft.Join) == 0 {
			return "", nil // only a join is refused without one
		}
		return "", fmt.Errorf("cannot determine which address to announce to the cluster: set --advertise-addr (or necropolis.advertise_addr) to host:port, using an address the other nodes reach this one at")
	}
	addr := net.JoinHostPort(ip.String(), port)
	n.AdvertiseAddr = addr
	n.Raft.AdvertiseAddr = addr
	return addr, nil
}

func dialableHostPort(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" || port == "0" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsUnspecified()
}

// detectOutboundIP returns the local address the host would use to reach the
// first resolvable target, else its default route, else its first global
// unicast address. Connecting a UDP socket only selects a route: nothing is
// sent.
func detectOutboundIP(targets []string) net.IP {
	for _, target := range targets {
		if ip := routeSource(strings.TrimSpace(target)); ip != nil {
			return ip
		}
	}
	// Documentation addresses (RFC 5737, RFC 3849): never local.
	for _, target := range []string{"192.0.2.1:9", "[2001:db8::1]:9"} {
		if ip := routeSource(target); ip != nil && !ip.IsLoopback() {
			return ip
		}
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.IsGlobalUnicast() {
			return ipNet.IP
		}
	}
	return nil
}

func routeSource(target string) net.IP {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", target)
	if err != nil {
		return nil
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil || addr.IP.IsUnspecified() || addr.IP.IsLinkLocalUnicast() {
		return nil
	}
	return addr.IP
}
