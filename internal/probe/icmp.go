package probe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"syscall"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// ICMPChecker implements ICMP ping checks
type ICMPChecker struct{}

// icmpConn is the part of icmp.PacketConn a check uses.
type icmpConn interface {
	WriteTo(b []byte, dst net.Addr) (int, error)
	ReadFrom(b []byte) (int, net.Addr, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

// listenICMP opens the socket; tests replace it to lose and forge packets.
var listenICMP = func(network string) (icmpConn, error) { return icmp.ListenPacket(network, "") }

// NewICMPChecker creates a new ICMP checker
func NewICMPChecker() *ICMPChecker {
	return &ICMPChecker{}
}

// Type returns the protocol identifier
func (c *ICMPChecker) Type() core.CheckType {
	return core.CheckICMP
}

// Validate checks configuration
func (c *ICMPChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target host is required")
	}

	// SSRF protection - validate target host
	// ICMP targets are hostnames or IPs, not URLs, so we check against blocked hosts/IPs
	if err := ValidateAddress(net.JoinHostPort(soul.Target, "0")); err != nil {
		return targetError("target", err)
	}

	return nil
}

// Judge performs the ICMP ping check
func (c *ICMPChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.ICMP
	if cfg == nil {
		cfg = &core.ICMPConfig{
			Count:    3,
			Interval: core.Duration{Duration: 200 * time.Millisecond},
		}
	}

	count := cfg.Count
	if count <= 0 {
		count = 3
	}
	interval := cfg.Interval.Duration
	if interval == 0 {
		interval = 200 * time.Millisecond
	}
	timeout := soul.Timeout.Duration
	if timeout == 0 {
		timeout = 5 * time.Second
	}

	// Resolve target and validate the resolved IP against the SSRF blocklist,
	// closing the DNS-rebinding window between Validate() and Judge().
	family := "ip"
	if cfg.IPv6 {
		family = "ip6"
	}
	addr, err := net.ResolveIPAddr(family, soul.Target)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("DNS resolution failed: %w", err)), nil
	}
	if err := DefaultValidator.Load().ValidateAddress(net.JoinHostPort(addr.IP.String(), "0")); err != nil {
		return failJudgment(soul, fmt.Errorf("ICMP SSRF validation failed: %w", err)), nil
	}

	isIPv6 := addr.IP.To4() == nil
	var network string
	var icmpType icmp.Type

	if isIPv6 {
		network = "ip6:ipv6-icmp"
		icmpType = ipv6.ICMPTypeEchoRequest
	} else {
		network = "ip4:icmp"
		icmpType = ipv4.ICMPTypeEcho
	}

	// Use unprivileged mode if not privileged (UDP instead of raw sockets)
	if !cfg.Privileged {
		if isIPv6 {
			network = "udp6"
		} else {
			network = "udp4"
		}
	}

	// Listen for ICMP packets
	conn, err := listenICMP(network)
	if err != nil {
		if !cfg.Privileged && errors.Is(err, syscall.EACCES) {
			// Unprivileged ping sockets are refused unless the process
			// group is in net.ipv4.ping_group_range (Linux).
			err = fmt.Errorf("%w (allow unprivileged ping with sysctl net.ipv4.ping_group_range=\"0 2147483647\"; the Helm chart sets it per pod)", err)
		}
		return failJudgment(soul, fmt.Errorf("ICMP listen failed: %w", err)), nil
	}
	defer conn.Close()

	replyType := icmp.Type(ipv4.ICMPTypeEchoReply)
	if isIPv6 {
		replyType = ipv6.ICMPTypeEchoReply
	}
	var dst net.Addr = addr
	if !cfg.Privileged {
		dst = &net.UDPAddr{IP: addr.IP, Zone: addr.Zone}
	}

	// Send every interval and collect replies in between, until all are in or
	// the time is up: a lost packet must not use up the others' time.
	end := time.Now().Add(timeout)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(end) {
		end = deadline
	}
	var latencies []float64
	id := int(rand.Uint32() & 0xffff) // #nosec G404 -- tells pingers apart, not a secret
	sent := 0
	received := 0
	readErrors := 0
	pending := make(map[int]time.Time, min(count, 1024))
	next := time.Now()
	reply := make([]byte, 1500)

	for received < count {
		if errors.Is(ctx.Err(), context.Canceled) {
			return failJudgment(soul, ctx.Err()), nil
		}
		now := time.Now()
		if !now.Before(end) || sent == count && len(pending) == 0 {
			break
		}
		if sent < count && !now.Before(next) {
			msg := icmp.Message{
				Type: icmpType,
				Body: &icmp.Echo{ID: id, Seq: sent & 0xffff, Data: []byte("AnubisWatch")},
			}
			msgBytes, err := msg.Marshal(nil)
			if err != nil {
				return failJudgment(soul, fmt.Errorf("failed to build ICMP packet: %w", err)), nil
			}
			next = now.Add(interval)
			// A packet that could not be sent counts as lost.
			if _, err := conn.WriteTo(msgBytes, dst); err == nil {
				pending[sent&0xffff] = now
			}
			sent++
		}

		wait := end
		if sent < count && next.Before(end) {
			wait = next
		}
		// Deadline is a hint; if it fails the subsequent Read errors anyway.
		_ = conn.SetReadDeadline(wait)
		n, peer, err := conn.ReadFrom(reply)
		if err != nil {
			var timedOut net.Error
			if !errors.As(err, &timedOut) || !timedOut.Timeout() {
				// Such as an ICMP error for a packet sent earlier. Do not spin
				// on a socket that only returns errors.
				if readErrors++; readErrors > count {
					break
				}
			}
			continue
		}
		arrived := time.Now()
		parsed, err := icmp.ParseMessage(replyType.Protocol(), reply[:n])
		if err != nil || parsed.Type != replyType || !sameHost(peer, addr.IP) {
			continue
		}
		// The kernel picks the ID of an unprivileged socket and delivers only
		// its replies; a raw socket sees those of every pinger.
		echo, ok := parsed.Body.(*icmp.Echo)
		if !ok || (cfg.Privileged && echo.ID != id) {
			continue
		}
		sentAt, ok := pending[echo.Seq]
		if !ok {
			continue // a duplicate
		}
		delete(pending, echo.Seq)
		received++
		latencies = append(latencies, float64(arrived.Sub(sentAt).Microseconds())/1000.0)
	}

	// Calculate statistics
	var packetLoss float64
	if sent > 0 {
		packetLoss = float64(sent-received) / float64(sent) * 100
	} else {
		packetLoss = 100
	}

	var minLat, maxLat, avgLat, jitter float64
	if len(latencies) > 0 {
		minLat = latencies[0]
		maxLat = latencies[0]
		sum := 0.0
		for _, l := range latencies {
			sum += l
			if l < minLat {
				minLat = l
			}
			if l > maxLat {
				maxLat = l
			}
		}
		avgLat = sum / float64(len(latencies))

		// Calculate jitter (mean deviation between consecutive packets)
		if len(latencies) > 1 {
			var devSum float64
			for i := 1; i < len(latencies); i++ {
				devSum += math.Abs(latencies[i] - latencies[i-1])
			}
			jitter = devSum / float64(len(latencies)-1)
		}
	}

	// Determine status
	avgDuration := time.Duration(avgLat * float64(time.Millisecond))
	status := core.SoulAlive
	message := fmt.Sprintf("ICMP: %d/%d packets received, %.1f%% loss, avg %.2fms",
		received, sent, packetLoss, avgLat)

	// Check failure conditions
	if received == 0 {
		status = core.SoulDead
		message = fmt.Sprintf("ICMP: all %d packets lost - host unreachable", sent)
	} else if cfg.MaxLossPercent > 0 && packetLoss > cfg.MaxLossPercent {
		status = core.SoulDegraded
		message = fmt.Sprintf("ICMP: %.1f%% packet loss exceeds threshold %.1f%%", packetLoss, cfg.MaxLossPercent)
	} else if cfg.Feather.Duration > 0 && avgDuration > cfg.Feather.Duration {
		status = core.SoulDegraded
		message = fmt.Sprintf("ICMP: avg latency %.2fms exceeds feather %s", avgLat, cfg.Feather.Duration)
	}

	return &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   avgDuration,
		Status:     status,
		StatusCode: 0,
		Message:    message,
		Details: &core.JudgmentDetails{
			PacketsSent:     sent,
			PacketsReceived: received,
			PacketLoss:      packetLoss,
			MinLatency:      minLat,
			AvgLatency:      avgLat,
			MaxLatency:      maxLat,
			Jitter:          jitter,
		},
	}, nil
}

// sameHost reports whether peer is a packet source at ip.
func sameHost(peer net.Addr, ip net.IP) bool {
	switch a := peer.(type) {
	case *net.IPAddr:
		return a.IP.Equal(ip)
	case *net.UDPAddr:
		return a.IP.Equal(ip)
	}
	return false
}
