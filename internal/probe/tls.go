package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// TLSChecker implements TLS certificate checks
type TLSChecker struct{}

func tlsServerName(target string) string {
	if host, _, err := net.SplitHostPort(target); err == nil {
		return host
	}
	return strings.Trim(target, "[]")
}

// NewTLSChecker creates a new TLS checker
func NewTLSChecker() *TLSChecker {
	return &TLSChecker{}
}

// Type returns the protocol identifier
func (c *TLSChecker) Type() core.CheckType {
	return core.CheckTLS
}

// Validate checks configuration
func (c *TLSChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target host:port is required")
	}

	// Normalize URL-shaped targets to the TCP endpoint used for the handshake.
	// Paths, queries, and fragments are HTTP concerns and must not become part
	// of the port passed to the dialer.
	target := soul.Target
	if strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "http://") {
		parsed, err := url.Parse(target)
		if err != nil || parsed.Hostname() == "" {
			return configError("target", "target must be a valid HTTP(S) URL or host:port")
		}
		port := parsed.Port()
		if port == "" {
			port = "443"
		}
		target = net.JoinHostPort(parsed.Hostname(), port)
	} else if net.ParseIP(target) != nil {
		target = net.JoinHostPort(target, "443")
	} else if strings.HasPrefix(target, "[") && strings.HasSuffix(target, "]") && net.ParseIP(target[1:len(target)-1]) != nil {
		target += ":443"
	} else if !strings.Contains(target, ":") {
		target += ":443"
	}

	// Update soul.Target with normalized value
	soul.Target = target

	// SSRF protection - validate target address
	if err := ValidateAddress(target); err != nil {
		return targetError("target", err)
	}

	// A protocol floor the checker cannot parse resolves to 0, which makes the
	// tls_version assertion read `state.Version >= 0` and never fail: the
	// operator would believe a floor was enforced while nothing was. Refuse it
	// here, where the probe engine and the journey executor surface the error.
	if soul.TLS != nil && soul.TLS.MinProtocol != "" && parseTLSVersion(soul.TLS.MinProtocol) == 0 {
		return configError("min_protocol", fmt.Sprintf(
			"unrecognized TLS protocol %q (use TLS1.2 or TLS1.3)", soul.TLS.MinProtocol))
	}

	return nil
}

// Judge performs the TLS certificate check
func (c *TLSChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.TLS
	if cfg == nil {
		cfg = &core.TLSConfig{
			ExpiryWarnDays:     30,
			ExpiryCriticalDays: 7,
			MinProtocol:        "TLS1.2",
		}
	}

	timeout := soul.Timeout.Duration
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	opCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()

	// Extract hostname from target for SNI and certificate verification.
	host := tlsServerName(soul.Target)

	// Configure TLS with proper verification
	tlsConfig := &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12, // Enforce TLS 1.2 minimum
	}

	// Set minimum protocol version from config (if specified and stricter)
	if cfg.MinProtocol != "" {
		version := parseTLSVersion(cfg.MinProtocol)
		if version > tlsConfig.MinVersion {
			tlsConfig.MinVersion = version
		}
	}

	// SSRF protection: dial the pinned literal IP so DNS rebinding between
	// Validate() and Judge() cannot redirect the connection, then perform
	// the TLS handshake with the original ServerName for SNI/verification.
	pinnedDial := DefaultValidator.Load().WrapDialerContext((&net.Dialer{Timeout: timeout}).DialContext)
	rawConn, err := pinnedDial(opCtx, "tcp", soul.Target)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("TLS connection failed: %w", err)), nil
	}
	stopDeadline, deadlineErr := bindConnDeadline(opCtx, rawConn, timeout)
	if deadlineErr != nil {
		rawConn.Close()
		return failJudgment(soul, fmt.Errorf("TLS deadline setup failed: %w", deadlineErr)), nil
	}
	defer stopDeadline()
	conn := tls.Client(rawConn, tlsConfig)
	if err := conn.HandshakeContext(opCtx); err != nil {
		rawConn.Close()
		return c.diagnoseTLSFailure(opCtx, soul, err, timeout), nil
	}
	defer conn.Close()

	duration := time.Since(start)

	// Get connection state
	state := conn.ConnectionState()

	judgment := &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		StatusCode: 0,
		TLSInfo:    extractTLSInfo(&state),
		Details:    &core.JudgmentDetails{},
	}

	// Run assertions
	assertions := make([]core.AssertionResult, 0)
	allPassed := true

	// Check certificate expiry
	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		sans := certificateSANs(cert)
		judgment.TLSInfo.SANs = sans
		judgment.TLSInfo.KeyBits = certificateKeyBits(cert)
		daysUntilExpiry := int(time.Until(cert.NotAfter).Hours() / 24)

		// Critical expiry check
		if cfg.ExpiryCriticalDays > 0 && daysUntilExpiry < cfg.ExpiryCriticalDays {
			judgment.Details.Assertions = append(assertions, core.AssertionResult{
				Type:     "certificate_expiry",
				Expected: fmt.Sprintf(">%d days", cfg.ExpiryCriticalDays),
				Actual:   fmt.Sprintf("%d days", daysUntilExpiry),
				Passed:   false,
			})
			judgment.Status = core.SoulDead
			judgment.Message = fmt.Sprintf("Certificate expires in %d days (critical threshold: %d)",
				daysUntilExpiry, cfg.ExpiryCriticalDays)
			return judgment, nil
		}

		// Warning expiry check
		if cfg.ExpiryWarnDays > 0 && daysUntilExpiry < cfg.ExpiryWarnDays {
			assertions = append(assertions, core.AssertionResult{
				Type:     "certificate_expiry",
				Expected: fmt.Sprintf(">%d days", cfg.ExpiryWarnDays),
				Actual:   fmt.Sprintf("%d days", daysUntilExpiry),
				Passed:   false,
			})
			allPassed = false
			judgment.Status = core.SoulDegraded
			judgment.Message = fmt.Sprintf("Certificate expires in %d days (warning threshold: %d)",
				daysUntilExpiry, cfg.ExpiryWarnDays)
		}

		// Protocol version check
		if cfg.MinProtocol != "" {
			minVersion := parseTLSVersion(cfg.MinProtocol)
			versionOK := state.Version >= minVersion
			assertions = append(assertions, core.AssertionResult{
				Type:     "tls_version",
				Expected: cfg.MinProtocol,
				Actual:   tlsVersionString(state.Version),
				Passed:   versionOK,
			})
			if !versionOK {
				allPassed = false
				if judgment.Status != core.SoulDead {
					judgment.Status = core.SoulDegraded
					judgment.Message = fmt.Sprintf("TLS version %s below minimum %s",
						tlsVersionString(state.Version), cfg.MinProtocol)
				}
			}
		}

		// Cipher suite check
		if len(cfg.ForbiddenCiphers) > 0 {
			cipherName := tls.CipherSuiteName(state.CipherSuite)
			forbidden := false
			for _, forbiddenCipher := range cfg.ForbiddenCiphers {
				if strings.Contains(cipherName, forbiddenCipher) {
					forbidden = true
					break
				}
			}
			assertions = append(assertions, core.AssertionResult{
				Type:     "cipher_suite",
				Expected: "not in forbidden list",
				Actual:   cipherName,
				Passed:   !forbidden,
			})
			if forbidden {
				allPassed = false
				if judgment.Status != core.SoulDead {
					judgment.Status = core.SoulDegraded
					judgment.Message = fmt.Sprintf("Cipher suite %s is in forbidden list", cipherName)
				}
			}
		}

		// SAN check
		if len(cfg.ExpectedSAN) > 0 {
			sanMatched := false
			for _, expected := range cfg.ExpectedSAN {
				if expectedIP := net.ParseIP(expected); expectedIP != nil {
					for _, ip := range cert.IPAddresses {
						if ip.Equal(expectedIP) {
							sanMatched = true
							break
						}
					}
				} else {
					for _, san := range cert.DNSNames {
						if matchesSAN(san, expected) {
							sanMatched = true
							break
						}
					}
				}
				if sanMatched {
					break
				}
			}
			assertions = append(assertions, core.AssertionResult{
				Type:     "san",
				Expected: strings.Join(cfg.ExpectedSAN, ", "),
				Actual:   strings.Join(sans, ", "),
				Passed:   sanMatched,
			})
			if !sanMatched {
				allPassed = false
				if judgment.Status != core.SoulDead {
					judgment.Status = core.SoulDead
					judgment.Message = fmt.Sprintf("SAN mismatch: expected %v, got %v",
						cfg.ExpectedSAN, sans)
					return judgment, nil
				}
			}
		}

		// Issuer check
		if cfg.ExpectedIssuer != "" {
			issuerMatched := strings.Contains(cert.Issuer.CommonName, cfg.ExpectedIssuer)
			for _, org := range cert.Issuer.Organization {
				if strings.Contains(org, cfg.ExpectedIssuer) {
					issuerMatched = true
					break
				}
			}
			assertions = append(assertions, core.AssertionResult{
				Type:     "issuer",
				Expected: cfg.ExpectedIssuer,
				Actual:   cert.Issuer.CommonName,
				Passed:   issuerMatched,
			})
			if !issuerMatched {
				allPassed = false
				if judgment.Status != core.SoulDead {
					judgment.Status = core.SoulDegraded
					judgment.Message = fmt.Sprintf("Issuer mismatch: expected %s, got %s",
						cfg.ExpectedIssuer, cert.Issuer.CommonName)
				}
			}
		}

		// OCSP stapling check
		if cfg.CheckOCSP {
			hasOCSP := len(state.OCSPResponse) > 0
			assertions = append(assertions, core.AssertionResult{
				Type:     "ocsp_stapling",
				Expected: "present",
				Actual:   boolToString(hasOCSP, "present", "absent"),
				Passed:   hasOCSP,
			})
			if !hasOCSP && judgment.Status != core.SoulDead {
				judgment.Status = core.SoulDegraded
				judgment.Message = "OCSP stapling not available"
			}
		}

		// Key size check
		if cfg.MinKeyBits > 0 {
			keySizeOK := keyStrength(cert, cfg.MinKeyBits) >= cfg.MinKeyBits
			assertions = append(assertions, core.AssertionResult{
				Type:     "key_size",
				Expected: fmt.Sprintf(">=%d bits", cfg.MinKeyBits),
				Actual:   fmt.Sprintf("%d bits", judgment.TLSInfo.KeyBits),
				Passed:   keySizeOK,
			})
			if !keySizeOK {
				allPassed = false
				judgment.Status = core.SoulDegraded
				judgment.Message = fmt.Sprintf("Certificate key size %d bits below minimum %d bits",
					judgment.TLSInfo.KeyBits, cfg.MinKeyBits)
			}
		}
	}

	judgment.Details.Assertions = assertions

	if judgment.Status == "" {
		if allPassed {
			judgment.Status = core.SoulAlive
			judgment.Message = fmt.Sprintf("TLS certificate valid, expires in %d days",
				judgment.TLSInfo.DaysUntilExpiry)
		} else {
			judgment.Status = core.SoulDegraded
			judgment.Message = "TLS certificate has issues"
		}
	}

	return judgment, nil
}

// diagnoseTLSFailure attempts to get certificate info even when TLS verification fails
func (c *TLSChecker) diagnoseTLSFailure(ctx context.Context, soul *core.Soul, dialErr error, timeout time.Duration) *core.Judgment {
	// HIGH-06: this runs only on the error path — Judge (above) already
	// attempted a secure dial and the handshake failed. We re-dial with
	// skip-verify so VerifyPeerCertificate can intercept the raw cert
	// chain for the diagnostic judgment; we never trust the result.
	// The captured certs are parsed into a *core.TLSInfo alongside the
	// original error — the judgment returned is always a failure, with
	// the cert chain attached for operator review.
	//
	// IMPORTANT: this path is NOT gated by K7's applySecurityGate. K7
	// only flips per-soul InsecureSkipVerify on HTTP/SMTP/IMAP/GRPC/
	// WebSocket configs; core.TLSConfig has no such field, so the TLS
	// checker is not in the gate's set. That's intentional — disabling
	// skip-verify here would defeat the diagnostic. The safety is that
	// the function never returns success: dialErr is always surfaced.
	// nosec G123 — intentional InsecureSkipVerify with custom VerifyPeerCertificate
	var capturedCerts []*x509.Certificate
	tlsConfig := &tls.Config{
		// G402 suppress: see HIGH-06 above. The K7 gate does NOT cover
		// this path; the safety here is that the function never
		// returns a successful judgment.
		InsecureSkipVerify: true, // #nosec G402 -- see HIGH-06 comment
		VerifyPeerCertificate: func(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
			certs := make([]*x509.Certificate, len(rawCerts))
			for i, rawCert := range rawCerts {
				cert, err := x509.ParseCertificate(rawCert)
				if err != nil {
					return nil // Don't fail the handshake
				}
				certs[i] = cert
			}
			capturedCerts = certs
			return nil // Never fail the handshake
		},
	}

	// SSRF: use pinned-IP dial for diagnostic TLS connections too.
	// The handshake uses the original hostname for SNI.
	tlsConfig.ServerName = tlsServerName(soul.Target)
	var diagConn net.Conn
	pinnedDiagDial := DefaultValidator.Load().WrapDialerContext((&net.Dialer{Timeout: timeout}).DialContext)
	rawDiagConn, dialDiagErr := pinnedDiagDial(ctx, "tcp", soul.Target)
	if dialDiagErr != nil {
		return failJudgment(soul, fmt.Errorf("TLS connection failed: %w", dialErr))
	}
	stopDeadline, deadlineErr := bindConnDeadline(ctx, rawDiagConn, timeout)
	if deadlineErr != nil {
		rawDiagConn.Close()
		return failJudgment(soul, fmt.Errorf("TLS diagnostic deadline failed: %w", deadlineErr))
	}
	defer stopDeadline()
	diagConn = tls.Client(rawDiagConn, tlsConfig)
	if err := diagConn.(*tls.Conn).HandshakeContext(ctx); err != nil {
		rawDiagConn.Close()
		return failJudgment(soul, fmt.Errorf("TLS diagnostic connection failed: %w", dialErr))
	}
	defer diagConn.Close()

	// Build TLSInfo from captured certificates
	var tlsInfo *core.TLSInfo
	if len(capturedCerts) > 0 {
		tlsInfo = extractTLSCertsOnly(capturedCerts)
	}

	// Build detailed error message based on the original error
	errMsg := fmt.Sprintf("TLS verification failed: %v", dialErr)
	if len(capturedCerts) > 0 {
		cert := capturedCerts[0]
		daysUntilExpiry := int(time.Until(cert.NotAfter).Hours() / 24)
		if daysUntilExpiry < 0 {
			errMsg = fmt.Sprintf("Certificate expired %d days ago", -daysUntilExpiry)
		} else {
			errMsg = fmt.Sprintf("Certificate expires in %d days but verification failed: %v", daysUntilExpiry, dialErr)
		}
	}

	judgment := failJudgment(soul, fmt.Errorf("%s", errMsg))
	judgment.TLSInfo = tlsInfo
	return judgment
}

// extractTLSCertsOnly builds TLSInfo from raw certificates without connection state.
func extractTLSCertsOnly(certs []*x509.Certificate) *core.TLSInfo {
	if len(certs) == 0 {
		return nil
	}
	cert := certs[0]
	keyType := "RSA"
	if cert.PublicKeyAlgorithm == x509.ECDSA {
		keyType = "ECDSA"
	}
	info := &core.TLSInfo{
		Issuer:          cert.Issuer.CommonName,
		Subject:         cert.Subject.CommonName,
		SANs:            certificateSANs(cert),
		NotBefore:       cert.NotBefore,
		NotAfter:        cert.NotAfter,
		DaysUntilExpiry: int(time.Until(cert.NotAfter).Hours() / 24),
		KeyType:         keyType,
		ChainLength:     len(certs),
		ChainValid:      len(certs) > 1,
	}
	return info
}

func certificateSANs(cert *x509.Certificate) []string {
	sans := append([]string(nil), cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}
	return sans
}

func certificateKeyBits(cert *x509.Certificate) int {
	switch key := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		if key != nil && key.N != nil {
			return key.N.BitLen()
		}
	case *ecdsa.PublicKey:
		if key != nil && key.Curve != nil {
			return key.Curve.Params().BitSize
		}
	case ed25519.PublicKey:
		return len(key) * 8
	}
	return 0
}

// keyStrength returns the key size to hold against minimum. A minimum of 1024
// or more is an RSA size that no elliptic-curve key reaches, so such a key
// counts as the RSA key of equal strength (NIST SP 800-57 part 1, table 2).
func keyStrength(cert *x509.Certificate, minimum int) int {
	bits := certificateKeyBits(cert)
	if _, isRSA := cert.PublicKey.(*rsa.PublicKey); isRSA || minimum < 1024 {
		return bits
	}
	switch {
	case bits >= 512:
		return 15360
	case bits >= 384:
		return 7680
	case bits >= 256:
		return 3072
	case bits >= 224:
		return 2048
	}
	return bits
}

func parseTLSVersion(s string) uint16 {
	s = strings.ToUpper(strings.ReplaceAll(s, ".", ""))
	switch s {
	case "TLS10", "TLS1", "10":
		return tls.VersionTLS10
	case "TLS11", "11":
		return tls.VersionTLS11
	case "TLS12", "12":
		return tls.VersionTLS12
	case "TLS13", "13":
		return tls.VersionTLS13
	default:
		return 0
	}
}

// matchesSAN checks if a SAN matches an expected pattern (supports wildcards)
func matchesSAN(san, expected string) bool {
	if expected == san {
		return true
	}
	// Simple wildcard matching - *.example.com matches only one level
	if strings.HasPrefix(expected, "*.") {
		suffix := expected[1:] // Remove *
		if !strings.HasSuffix(san, suffix) {
			return false
		}
		// Ensure only one level matches (e.g., *.example.com matches api.example.com but not api.sub.example.com)
		prefix := strings.TrimSuffix(san, suffix)
		return !strings.Contains(prefix, ".")
	}
	return false
}
