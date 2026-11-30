package probe

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// TCPChecker implements TCP health checks
type TCPChecker struct{}

// NewTCPChecker creates a new TCP checker
func NewTCPChecker() *TCPChecker {
	return &TCPChecker{}
}

// Type returns the protocol identifier
func (c *TCPChecker) Type() core.CheckType {
	return core.CheckTCP
}

// Validate checks configuration
func (c *TCPChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target host:port is required")
	}
	if _, _, err := net.SplitHostPort(soul.Target); err != nil {
		return configError("target", "target must be in host:port format")
	}

	// SSRF protection - validate target address
	if err := ValidateAddress(soul.Target); err != nil {
		return configError("target", fmt.Sprintf("SSRF validation failed: %v", err))
	}

	if cfg := soul.TCP; cfg != nil && cfg.Protocol != "" {
		if !validTCPProtocol(cfg.Protocol) {
			return configError("tcp.protocol", "protocol must be one of: postgres, mysql")
		}
		if cfg.Send != "" || cfg.ExpectRegex != "" || cfg.BannerMatch != "" {
			return configError("tcp.protocol", "protocol cannot be combined with send, expect_regex or banner_match")
		}
	}

	return nil
}

// Judge performs the TCP check
func (c *TCPChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.TCP
	if cfg == nil {
		cfg = &core.TCPConfig{}
	}

	timeout := soul.Timeout.Duration
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	// SSRF: wrap dialer with DNS-rebinding protection (re-resolves hostname
	// and dials the validated literal IP, preventing TOCTOU attacks)
	start := time.Now()
	dialCtx := DefaultValidator.Load().WrapDialerContext((&net.Dialer{Timeout: timeout}).DialContext)
	conn, err := dialCtx(ctx, "tcp", soul.Target)
	duration := time.Since(start)

	if err != nil {
		return &core.Judgment{
			ID:         core.GenerateID(),
			SoulID:     soul.ID,
			Timestamp:  time.Now().UTC(),
			Duration:   duration,
			Status:     core.SoulDead,
			StatusCode: 0,
			Message:    fmt.Sprintf("TCP connection failed: %s", err),
			Details:    &core.JudgmentDetails{},
		}, nil
	}
	defer conn.Close()

	// Build judgment
	judgment := &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		StatusCode: 0,
		Details:    &core.JudgmentDetails{},
	}

	// Database handshake (tcp.protocol)
	if cfg.Protocol != "" {
		stopDeadline, deadlineErr := bindConnDeadline(ctx, conn, 5*time.Second)
		if deadlineErr != nil {
			return failJudgment(soul, fmt.Errorf("TCP I/O deadline failed: %w", deadlineErr)), nil
		}
		defer stopDeadline()
		ok, detail := runTCPProtocol(conn, cfg.Protocol)
		judgment.Duration = time.Since(start)
		judgment.Details.Banner = detail
		judgment.Details.Assertions = append(judgment.Details.Assertions, core.AssertionResult{
			Type:     "protocol",
			Expected: cfg.Protocol,
			Actual:   detail,
			Passed:   ok,
		})
		judgment.Message = detail
		if ok {
			judgment.Status = core.SoulAlive
		} else {
			judgment.Status = core.SoulDead
		}
		return judgment, nil
	}

	// Banner grab / send-expect
	if cfg.BannerMatch != "" || cfg.ExpectRegex != "" || cfg.Send != "" {
		stopDeadline, deadlineErr := bindConnDeadline(ctx, conn, 5*time.Second)
		if deadlineErr != nil {
			return failJudgment(soul, fmt.Errorf("TCP I/O deadline failed: %w", deadlineErr)), nil
		}
		defer stopDeadline()
		// Cap everything read from the peer at maxBannerSize: ReadString has no
		// limit of its own, so a newline-less or endless stream would otherwise
		// be buffered whole into memory for the duration of the deadline.
		reader := bufio.NewReader(io.LimitReader(conn, maxBannerSize))

		// Send payload if configured
		if cfg.Send != "" {
			if _, err := conn.Write([]byte(cfg.Send)); err != nil {
				conn.Close()
				return &core.Judgment{
					ID:         core.GenerateID(),
					SoulID:     soul.ID,
					Timestamp:  time.Now().UTC(),
					Duration:   time.Since(start),
					Status:     core.SoulDead,
					StatusCode: 0,
					Message:    fmt.Sprintf("TCP send failed: %s", err),
					Details:    &core.JudgmentDetails{},
				}, nil
			}
		}

		// Read response
		banner, err := reader.ReadString('\n')
		if err != nil && banner == "" {
			// Try reading without delimiter (limited to maxBannerSize)
			buf := make([]byte, maxBannerSize)
			n, _ := io.ReadFull(reader, buf[:])
			banner = string(buf[:n])
		}

		judgment.Details.Banner = strings.TrimSpace(banner)

		// Banner match assertion
		if cfg.BannerMatch != "" {
			matched := strings.Contains(strings.ToLower(banner), strings.ToLower(cfg.BannerMatch))
			judgment.Details.Assertions = append(judgment.Details.Assertions, core.AssertionResult{
				Type:     "banner_match",
				Expected: cfg.BannerMatch,
				Actual:   truncateString(banner, 200),
				Passed:   matched,
			})
			if !matched {
				judgment.Status = core.SoulDead
				judgment.Message = fmt.Sprintf("TCP connect OK, banner mismatch: expected '%s', got '%s'",
					cfg.BannerMatch, truncateString(banner, 100))
				return judgment, nil
			}
		}

		// Regex assertion
		if cfg.ExpectRegex != "" {
			re, err := regexp.Compile(cfg.ExpectRegex)
			matched := err == nil && re.MatchString(banner)
			judgment.Details.Assertions = append(judgment.Details.Assertions, core.AssertionResult{
				Type:     "expect_regex",
				Expected: cfg.ExpectRegex,
				Actual:   truncateString(banner, 200),
				Passed:   matched,
			})
			if !matched {
				judgment.Status = core.SoulDead
				judgment.Message = "TCP connect OK, response did not match expected pattern"
				return judgment, nil
			}
		}
	}

	judgment.Status = core.SoulAlive
	judgment.Message = fmt.Sprintf("TCP connect to %s in %s", soul.Target, duration.Round(time.Millisecond))
	return judgment, nil
}

// UDPChecker implements UDP health checks
type UDPChecker struct{}

// NewUDPChecker creates a new UDP checker
func NewUDPChecker() *UDPChecker {
	return &UDPChecker{}
}

// Type returns the protocol identifier
func (c *UDPChecker) Type() core.CheckType {
	return core.CheckUDP
}

// Validate checks configuration
func (c *UDPChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target host:port is required")
	}
	if _, _, err := net.SplitHostPort(soul.Target); err != nil {
		return configError("target", "target must be in host:port format")
	}

	// SSRF protection - validate target address
	if err := ValidateAddress(soul.Target); err != nil {
		return configError("target", fmt.Sprintf("SSRF validation failed: %v", err))
	}

	return nil
}

// Judge performs the UDP check
func (c *UDPChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.UDP
	if cfg == nil {
		cfg = &core.UDPConfig{}
	}

	timeout := soul.Timeout.Duration
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	// Resolve address and validate the resolved IP against the SSRF blocklist
	// so an attacker that changes DNS between Validate() and Judge() cannot
	// redirect the packet to an internal/metadata address.
	addr, err := net.ResolveUDPAddr("udp", soul.Target)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("failed to resolve address: %w", err)), nil
	}
	if !addr.IP.IsUnspecified() {
		if err := DefaultValidator.Load().ValidateAddress(net.JoinHostPort(addr.IP.String(), "0")); err != nil {
			return failJudgment(soul, fmt.Errorf("UDP SSRF validation failed: %w", err)), nil
		}
	}

	// Create UDP connection to the validated, resolved address
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("failed to create UDP socket: %w", err)), nil
	}
	defer conn.Close()

	stopDeadline, err := bindConnDeadline(ctx, conn, timeout)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("failed to set UDP deadline: %w", err)), nil
	}
	defer stopDeadline()

	// Build payload
	var payload []byte
	if cfg.SendHex != "" {
		payload, err = hex.DecodeString(strings.ReplaceAll(cfg.SendHex, " ", ""))
		if err != nil {
			return failJudgment(soul, fmt.Errorf("invalid hex payload: %w", err)), nil
		}
	}

	// Send packet
	start := time.Now()
	if len(payload) > 0 {
		_, err = conn.Write(payload)
		if err != nil {
			return failJudgment(soul, fmt.Errorf("failed to send UDP packet: %w", err)), nil
		}
	}

	// Wait for response (limited to maxBannerSize)
	buf := make([]byte, maxBannerSize)
	n, err := conn.Read(buf)
	duration := time.Since(start)

	if err != nil {
		return &core.Judgment{
			ID:         core.GenerateID(),
			SoulID:     soul.ID,
			Timestamp:  time.Now().UTC(),
			Duration:   duration,
			Status:     core.SoulDead,
			StatusCode: 0,
			Message:    fmt.Sprintf("UDP no response: %s", err),
			Details:    &core.JudgmentDetails{},
		}, nil
	}

	response := string(buf[:n])

	// Check expected content
	if cfg.ExpectContains != "" {
		if !strings.Contains(response, cfg.ExpectContains) {
			return &core.Judgment{
				ID:         core.GenerateID(),
				SoulID:     soul.ID,
				Timestamp:  time.Now().UTC(),
				Duration:   duration,
				Status:     core.SoulDead,
				StatusCode: 0,
				Message:    fmt.Sprintf("UDP response does not contain expected: '%s'", cfg.ExpectContains),
				Details: &core.JudgmentDetails{
					Banner: truncateString(response, 200),
				},
			}, nil
		}
	}

	return &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		Status:     core.SoulAlive,
		StatusCode: 0,
		Message:    fmt.Sprintf("UDP response received in %s", duration.Round(time.Millisecond)),
		Details: &core.JudgmentDetails{
			Banner: truncateString(response, 200),
		},
	}, nil
}
