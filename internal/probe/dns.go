package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// DNSChecker implements DNS resolution checks
type DNSChecker struct{}

func normalizeNameserverAddress(nameserver string) (string, error) {
	nameserver = strings.TrimSpace(nameserver)
	if nameserver == "" {
		return "", fmt.Errorf("nameserver is empty")
	}
	if host, port, err := net.SplitHostPort(nameserver); err == nil {
		if host == "" || port == "" {
			return "", fmt.Errorf("invalid nameserver address %q", nameserver)
		}
		return net.JoinHostPort(strings.Trim(host, "[]"), port), nil
	}
	if strings.ContainsAny(nameserver, "[]") {
		return "", fmt.Errorf("invalid nameserver address %q", nameserver)
	}
	bare := nameserver
	if ip := net.ParseIP(bare); ip != nil {
		return net.JoinHostPort(ip.String(), "53"), nil
	}
	if strings.ContainsAny(bare, "[]") || strings.Contains(bare, ":") {
		return "", fmt.Errorf("invalid nameserver address %q", nameserver)
	}
	return net.JoinHostPort(bare, "53"), nil
}

// dnsNamesEqual compares two DNS names: case-insensitive, ignoring the
// trailing root dot that resolvers commonly append.
func dnsNamesEqual(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

// dnsMXValue is an MX record value split into its parts.
type dnsMXValue struct {
	preference    int
	hasPreference bool
	host          string
}

// parseDNSMX splits an MX record value ("<preference> <host>") into its parts.
// A bare host name yields a value without a preference.
func parseDNSMX(value string) dnsMXValue {
	fields := strings.Fields(value)
	if len(fields) < 2 {
		return dnsMXValue{host: strings.TrimSpace(value)}
	}
	parsed := dnsMXValue{host: fields[len(fields)-1]}
	if preference, err := strconv.Atoi(fields[0]); err == nil {
		parsed.preference = preference
		parsed.hasPreference = true
	}
	return parsed
}

// dnsSRVValue is an SRV record value split into its parts. The has* flags
// record which fields were actually present in the value: an SRV value that
// omits priority or weight must not be treated as carrying priority 0 or
// weight 0, otherwise a short "host:port" expectation is compared against the
// resolved record's priority and weight and never matches.
type dnsSRVValue struct {
	priority    int
	weight      int
	port        int
	hasPriority bool
	hasWeight   bool
	hasPort     bool
	// hasMeta reports whether the value carried complete metadata, i.e.
	// both priority and weight were parsed.
	hasMeta bool
	target  string
}

// parseDNSSRV splits an SRV record value into its parts. Two renderings are
// accepted: "<target>:<port> (priority=N, weight=M)" (as produced by resolve)
// and the dig/host presentation form "<priority> <weight> <port> <target>".
// A bare target name yields a value without metadata.
func parseDNSSRV(value string) dnsSRVValue {
	trimmed := strings.TrimSpace(value)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return dnsSRVValue{}
	}
	parsed := dnsSRVValue{target: trimmed}
	if idx := strings.IndexByte(fields[0], ':'); idx > 0 {
		parsed.target = fields[0][:idx]
		if port, err := strconv.Atoi(fields[0][idx+1:]); err == nil {
			parsed.port = port
			parsed.hasPort = true
		}
		if priority, ok := dnsExtractInt(trimmed, "priority="); ok {
			parsed.priority = priority
			parsed.hasPriority = true
		}
		if weight, ok := dnsExtractInt(trimmed, "weight="); ok {
			parsed.weight = weight
			parsed.hasWeight = true
		}
		parsed.hasMeta = parsed.hasPriority && parsed.hasWeight
		return parsed
	}
	if len(fields) >= 4 {
		if priority, err := strconv.Atoi(fields[0]); err == nil {
			parsed.priority = priority
			parsed.hasPriority = true
		}
		if weight, err := strconv.Atoi(fields[1]); err == nil {
			parsed.weight = weight
			parsed.hasWeight = true
		}
		if port, err := strconv.Atoi(fields[2]); err == nil {
			parsed.port = port
			parsed.hasPort = true
		}
		parsed.target = fields[len(fields)-1]
		parsed.hasMeta = parsed.hasPriority && parsed.hasWeight
	}
	return parsed
}

// dnsExtractInt reads the integer that follows marker in s.
func dnsExtractInt(s, marker string) (int, bool) {
	idx := strings.Index(s, marker)
	if idx < 0 {
		return 0, false
	}
	rest := s[idx+len(marker):]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 || (end < len(rest) && !strings.ContainsRune(", )", rune(rest[end]))) {
		return 0, false
	}
	value, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0, false
	}
	return value, true
}

// dnsRecordMatches reports whether a resolved record value satisfies an
// expectation. Record types whose value is a domain name are compared with
// DNS-name equality (case-insensitive, trailing root dot ignored); all other
// record types keep an exact comparison. For MX and SRV only the domain-name
// part of the value gets name equality — the preference, port, priority and
// weight are not names and stay exact.
func dnsRecordMatches(recordType, actual, expected string) bool {
	switch recordType {
	case "A", "AAAA":
		// An IPv6 address has many spellings.
		if got, want := net.ParseIP(actual), net.ParseIP(expected); got != nil && want != nil {
			return got.Equal(want)
		}
		return actual == expected
	case "CNAME", "NS", "PTR":
		return dnsNamesEqual(actual, expected)
	case "SOA":
		return slices.EqualFunc(strings.Fields(actual), strings.Fields(expected), dnsNamesEqual)
	case "MX":
		if actual == expected {
			return true
		}
		got, want := parseDNSMX(actual), parseDNSMX(expected)
		if fields := strings.Fields(expected); len(fields) > 2 || (len(fields) == 2 && !want.hasPreference) {
			return false
		}
		if !dnsNamesEqual(got.host, want.host) {
			return false
		}
		if got.hasPreference && want.hasPreference {
			return got.preference == want.preference
		}
		return true
	case "SRV":
		if actual == expected {
			return true
		}
		fields := strings.Fields(expected)
		if len(fields) > 1 {
			if strings.Contains(fields[0], ":") {
				metadata := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expected), fields[0]))
				seen := map[string]bool{}
				for _, item := range strings.FieldsFunc(metadata, func(r rune) bool { return strings.ContainsRune("(), \t", r) }) {
					name, value, ok := strings.Cut(item, "=")
					if !ok || (name != "priority" && name != "weight") || seen[name] {
						return false
					}
					if _, err := strconv.ParseUint(value, 10, 16); err != nil {
						return false
					}
					seen[name] = true
				}
				if len(seen) == 0 {
					return false
				}
			} else if len(fields) != 4 {
				return false
			}
		}
		got, want := parseDNSSRV(actual), parseDNSSRV(expected)
		// A malformed metadata field must not become a wildcard.
		if strings.Contains(expected, "priority=") && !want.hasPriority ||
			strings.Contains(expected, "weight=") && !want.hasWeight ||
			!strings.Contains(expected, ":") && len(strings.Fields(expected)) >= 4 && !want.hasMeta {
			return false
		}
		// Only a bare target can omit the port.
		if !want.hasPort && want.target != strings.TrimSpace(expected) {
			return false
		}
		if !dnsNamesEqual(got.target, want.target) {
			return false
		}
		// Only the metadata fields present on both sides constrain the
		// match: a "host:port" expectation carries no priority or weight,
		// so it must not be compared against the resolved record's values.
		if got.hasPriority && want.hasPriority && got.priority != want.priority {
			return false
		}
		if got.hasWeight && want.hasWeight && got.weight != want.weight {
			return false
		}
		if got.hasPort && want.hasPort && got.port != want.port {
			return false
		}
		return true
	default:
		return actual == expected
	}
}

// NewDNSChecker creates a new DNS checker
func NewDNSChecker() *DNSChecker {
	return &DNSChecker{}
}

// Type returns the protocol identifier
func (c *DNSChecker) Type() core.CheckType {
	return core.CheckDNS
}

// Validate checks configuration
func (c *DNSChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target domain is required")
	}

	// SSRF protection - validate target domain
	// DNS targets are domain names, not URLs, so we check against blocked hosts
	if err := ValidateAddress(net.JoinHostPort(soul.Target, "53")); err != nil {
		return targetError("target", err)
	}

	// SSRF protection - validate configured nameservers so a user who can
	// create/update DNS probes cannot force the service to send UDP traffic
	// to internal/private/link-local addresses.
	if soul.DNS != nil {
		for _, ns := range soul.DNS.Nameservers {
			normalized, err := normalizeNameserverAddress(ns)
			if err != nil {
				return configError("dns.nameservers", err.Error())
			}
			if err := ValidateAddress(normalized); err != nil {
				return configError("dns.nameservers", fmt.Sprintf("SSRF validation failed for nameserver %q: %v", ns, err))
			}
		}
	}

	return nil
}

// Judge performs the DNS check
func (c *DNSChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.DNS
	if cfg == nil {
		cfg = &core.DNSConfig{RecordType: "A"}
	}

	recordType := strings.ToUpper(cfg.RecordType)
	if recordType == "" {
		recordType = "A"
	}

	nameservers := cfg.Nameservers
	if len(nameservers) == 0 {
		nameservers = []string{"8.8.8.8:53", "1.1.1.1:53"}
	}

	start := time.Now()

	// For propagation checking, query all nameservers
	if cfg.PropagationCheck {
		return c.judgePropagation(ctx, soul, cfg, nameservers, start)
	}

	// Ask the nameservers in turn until one answers. "No such name" is an answer.
	var records []string
	var err error
	nameserver := ""
	for i, ns := range nameservers {
		got, nsErr := c.resolveWithin(ctx, len(nameservers)-i, soul.Target, recordType, ns)
		if i == 0 || nsErr == nil {
			records, err, nameserver = got, nsErr, ns
		}
		var dnsErr *net.DNSError
		if nsErr == nil || ctx.Err() != nil {
			break
		}
		if errors.As(nsErr, &dnsErr) && dnsErr.IsNotFound {
			err = nsErr
			break
		}
	}
	duration := time.Since(start)

	if err != nil {
		return &core.Judgment{
			ID:         core.GenerateID(),
			SoulID:     soul.ID,
			Timestamp:  time.Now().UTC(),
			Duration:   duration,
			Status:     core.SoulDead,
			StatusCode: 0,
			Message:    fmt.Sprintf("DNS resolution failed: %s", err),
			Details: &core.JudgmentDetails{
				ResolvedAddresses: []string{},
			},
		}, nil
	}

	dnssecRequested := cfg.DNSSECValidate
	var dnssecAssertion core.AssertionResult
	if dnssecRequested {
		dnssecAssertion = c.checkDNSSEC(ctx, soul.Target, nameserver)
	}

	judgment := &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		StatusCode: 0,
		Details: &core.JudgmentDetails{
			ResolvedAddresses: records,
		},
	}

	// Expected value assertion
	if len(cfg.Expected) > 0 {
		allFound := true
		missing := []string{}
		for _, exp := range cfg.Expected {
			found := false
			for _, rec := range records {
				if dnsRecordMatches(recordType, rec, exp) {
					found = true
					break
				}
			}
			if !found {
				allFound = false
				missing = append(missing, exp)
			}
		}

		judgment.Details.Assertions = append(judgment.Details.Assertions, core.AssertionResult{
			Type:     "expected_records",
			Expected: strings.Join(cfg.Expected, ", "),
			Actual:   strings.Join(records, ", "),
			Passed:   allFound,
		})

		if !allFound {
			judgment.Status = core.SoulDead
			judgment.Message = fmt.Sprintf("DNS %s resolved to %s, missing expected: %s",
				recordType, strings.Join(records, ", "), strings.Join(missing, ", "))
			if dnssecRequested {
				judgment.Details.DNSSECValid = &dnssecAssertion.Passed
				judgment.Details.Assertions = append(judgment.Details.Assertions, dnssecAssertion)
			}
			return judgment, nil
		}
	}

	// DNSSEC validation result
	if dnssecRequested {
		judgment.Details.DNSSECValid = &dnssecAssertion.Passed
		judgment.Details.Assertions = append(judgment.Details.Assertions, dnssecAssertion)
		if !dnssecAssertion.Passed {
			judgment.Status = core.SoulDead
			judgment.Message = fmt.Sprintf("DNSSEC validation failed: %s", dnssecAssertion.Actual)
			return judgment, nil
		}
	}

	judgment.Status = core.SoulAlive
	judgment.Message = fmt.Sprintf("DNS %s resolved to %s in %s",
		recordType, strings.Join(records, ", "), duration.Round(time.Millisecond))
	if dnssecRequested && dnssecAssertion.Passed {
		judgment.Message += " (DNSSEC valid)"
	}

	return judgment, nil
}

// resolveWithin is resolve with an equal share of the time left for each of the
// remaining nameservers, so one that never answers leaves time for the next.
func (c *DNSChecker) resolveWithin(ctx context.Context, remaining int, domain, recordType, nameserver string) ([]string, error) {
	if deadline, ok := ctx.Deadline(); ok && remaining > 1 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(deadline)/time.Duration(remaining))
		defer cancel()
	}
	return c.resolve(ctx, domain, recordType, nameserver)
}

// checkDNSSEC asks whether nameserver returns domain signed and validated.
func (c *DNSChecker) checkDNSSEC(ctx context.Context, domain, nameserver string) core.AssertionResult {
	signatures, validated, err := c.queryDNSSEC(ctx, domain, nameserver)
	result := core.AssertionResult{Type: "dnssec", Expected: "signed"}
	switch {
	case err != nil:
		result.Actual = fmt.Sprintf("query failed: %s", err)
	case validated:
		result.Actual = "valid (AD flag set by resolver)"
		result.Passed = true
	case len(signatures) == 0:
		result.Actual = "not signed (no RRSIG records)"
	default:
		result.Expected = "validated"
		result.Actual = "signed but not validated (AD not set)"
	}
	return result
}

// judgePropagation checks DNS propagation across multiple nameservers
func (c *DNSChecker) judgePropagation(ctx context.Context, soul *core.Soul, cfg *core.DNSConfig, nameservers []string, start time.Time) (*core.Judgment, error) {
	recordType := strings.ToUpper(cfg.RecordType)
	if recordType == "" {
		recordType = "A"
	}

	results := make(map[string]bool, len(nameservers))
	var resolvedRecords []string
	answered := "" // the first nameserver that has the expected records

	for i, ns := range nameservers {
		records, err := c.resolveWithin(ctx, len(nameservers)-i, soul.Target, recordType, ns)
		if err != nil {
			results[ns] = false
			continue
		}

		if len(cfg.Expected) > 0 {
			// Check if resolved matches expected
			allMatch := true
			for _, exp := range cfg.Expected {
				found := false
				for _, rec := range records {
					if dnsRecordMatches(recordType, rec, exp) {
						found = true
						break
					}
				}
				if !found {
					allMatch = false
					break
				}
			}
			results[ns] = allMatch
		} else {
			results[ns] = len(records) > 0
		}

		if answered == "" && results[ns] {
			answered = ns
		}
		if len(resolvedRecords) == 0 && len(records) > 0 {
			resolvedRecords = records
		}
	}

	duration := time.Since(start)

	// Calculate propagation percentage
	propagated := 0
	for _, ok := range results {
		if ok {
			propagated++
		}
	}
	propagationPercent := float64(propagated) / float64(len(nameservers)) * 100

	threshold := cfg.PropagationThreshold
	if threshold == 0 {
		threshold = 100
	}

	status := core.SoulAlive
	message := fmt.Sprintf("DNS %s propagation: %.0f%% (%d/%d nameservers)",
		recordType, propagationPercent, propagated, len(nameservers))

	if int(propagationPercent) < threshold {
		status = core.SoulDegraded
		message = fmt.Sprintf("DNS %s propagation %.0f%% below threshold %d%%",
			recordType, propagationPercent, threshold)
	}
	if propagated == 0 {
		status = core.SoulDead
		message = fmt.Sprintf("DNS %s: none of %d nameservers has the expected answer", recordType, len(nameservers))
	}

	judgment := &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		Status:     status,
		StatusCode: 0,
		Message:    message,
		Details: &core.JudgmentDetails{
			ResolvedAddresses: resolvedRecords,
			PropagationResult: results,
		},
	}
	if cfg.DNSSECValidate && answered != "" {
		dnssec := c.checkDNSSEC(ctx, soul.Target, answered)
		judgment.Details.DNSSECValid = &dnssec.Passed
		judgment.Details.Assertions = append(judgment.Details.Assertions, dnssec)
		if !dnssec.Passed {
			judgment.Status = core.SoulDead
			judgment.Message = fmt.Sprintf("DNSSEC validation failed: %s", dnssec.Actual)
		}
	}
	return judgment, nil
}

// queryDNSSEC queries a nameserver with DNSSEC (DO bit set) and returns
// RRSIG records found and whether the AD (Authenticated Data) flag is set.
func (c *DNSChecker) queryDNSSEC(ctx context.Context, domain, nameserver string) (rrsigRecords []string, adFlag bool, err error) {
	nameserver, err = normalizeNameserverAddress(nameserver)
	if err != nil {
		return nil, false, err
	}

	// Build DNS query with EDNS0 DO bit for the target domain
	// Query for the original record type, not RRSIG, since AD flag is what matters
	msg := buildDNSQueryWithEDNS0(domain, 0x01 /* A record */, true /* DO bit */)

	dnsDial := DefaultValidator.Load().WrapDialerContext((&net.Dialer{Timeout: 5 * time.Second}).DialContext)
	conn, err := dnsDial(ctx, "udp", nameserver)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()
	stopDeadline, err := bindConnDeadline(ctx, conn, 5*time.Second)
	if err != nil {
		return nil, false, err
	}
	defer stopDeadline()

	// Prefix with 2-byte length for TCP-style, but for UDP just send raw
	_, err = conn.Write(msg)
	if err != nil {
		return nil, false, err
	}

	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, false, err
	}

	return parseDNSSECResponse(buf[:n])
}

// buildDNSQueryWithEDNS0 builds a DNS query message with EDNS0 OPT record.
// Returns the wire-format message.
func buildDNSQueryWithEDNS0(domain string, qtype uint16, doBit bool) []byte {
	msgID := uint16(0xABCD) // Fixed ID for simplicity

	// Header: ID(2) + Flags(2) + QDCOUNT(2) + ANCOUNT(2) + NSCOUNT(2) + ARCOUNT(2)
	header := make([]byte, 12)
	binary.BigEndian.PutUint16(header[0:2], msgID)
	// Flags: RD=1 (recursion desired), QR=0 (query)
	binary.BigEndian.PutUint16(header[2:4], 0x0100)
	binary.BigEndian.PutUint16(header[4:6], 1) // QDCOUNT = 1

	// Question section
	question := encodeDNSName(domain)
	question = append(question, byte(qtype>>8), byte(qtype)) // QTYPE
	question = append(question, 0, 1)                        // QCLASS = IN

	// ARCOUNT will be 1 if EDNS0 is added
	questionLen := len(question)

	if doBit {
		binary.BigEndian.PutUint16(header[10:12], 1) // ARCOUNT = 1 (EDNS0 OPT)
	}

	// EDNS0 OPT record
	// NAME: root (0), TYPE: OPT(41), UDP: 4096, RDLEN: 0. The TTL field holds
	// extended RCODE, version and 16 flag bits, of which DO is the first
	// (RFC 6891 section 6.1.3).
	edns0 := []byte{
		0x00,       // NAME: root
		0x00, 0x29, // TYPE: OPT (41)
		0x10, 0x00, // UDP payload: 4096
	}
	if doBit {
		edns0 = append(edns0, 0x00, 0x00, 0x80, 0x00) // RCODE=0, VERSION=0, DO=1
	} else {
		edns0 = append(edns0, 0x00, 0x00, 0x00, 0x00)
	}
	edns0 = append(edns0, 0x00, 0x00) // RDLEN = 0

	msg := make([]byte, 0, 12+questionLen+len(edns0))
	msg = append(msg, header...)
	msg = append(msg, question...)
	msg = append(msg, edns0...)

	return msg
}

// parseDNSSECResponse parses a DNS response and extracts RRSIG records and AD flag.
func parseDNSSECResponse(msg []byte) (rrsigRecords []string, adFlag bool, err error) {
	if len(msg) < 12 {
		return nil, false, fmt.Errorf("DNS response too short")
	}

	// Parse header
	// flags := binary.BigEndian.Uint16(msg[2:4])
	anCount := int(binary.BigEndian.Uint16(msg[6:8]))
	arCount := int(binary.BigEndian.Uint16(msg[10:12]))

	// AD flag is bit 5 of the first flags byte (flags[3] & 0x20)
	adFlag = (msg[3] & 0x20) != 0

	// Skip to question section
	offset := 12

	// Skip question section (parse to get past it)
	if offset < len(msg) {
		_, qOffset := skipDNSName(msg, offset)
		if qOffset > offset {
			offset = qOffset + 4 // QTYPE(2) + QCLASS(2)
		}
	}

	// Parse answer section - look for RRSIG records (type 46)
	for i := 0; i < anCount && offset < len(msg); i++ {
		nameStart := offset
		_, nameEnd := skipDNSName(msg, offset)
		if nameEnd <= offset {
			break
		}
		offset = nameEnd

		if offset+10 > len(msg) {
			break
		}

		rtype := binary.BigEndian.Uint16(msg[offset : offset+2])
		// rdlength := binary.BigEndian.Uint16(msg[offset+8 : offset+10])
		offset += 10

		if rtype == 46 { // RRSIG
			// Extract the covered type and signer from RRSIG data
			name := extractRRSIGInfo(msg, nameStart, offset)
			if name != "" {
				rrsigRecords = append(rrsigRecords, name)
			}
		}

		// Skip RDATA (we already advanced past the fixed header)
		// Actually we need rdlength - let's re-read it
	}

	// Also check additional section for RRSIG
	_ = arCount // For now, we have what we need from answer section

	// Re-parse answer section properly for RRSIG
	offset = 12
	// Skip question
	if offset < len(msg) {
		_, qOffset := skipDNSName(msg, offset)
		if qOffset > offset {
			offset = qOffset + 4
		}
	}

	for i := 0; i < anCount && offset < len(msg); i++ {
		_, nameEnd := skipDNSName(msg, offset)
		if nameEnd <= offset || nameEnd+10 > len(msg) {
			break
		}
		offset = nameEnd
		rtype := binary.BigEndian.Uint16(msg[offset : offset+2])
		rdlength := int(binary.BigEndian.Uint16(msg[offset+8 : offset+10]))
		offset += 10

		if rtype == 46 && rdlength > 0 && offset+2 <= len(msg) && offset+rdlength <= len(msg) {
			// Parse RRSIG RDATA
			typeCovered := binary.BigEndian.Uint16(msg[offset : offset+2])
			// Parse signer name
			_, signerEnd := skipDNSName(msg, offset+18)
			if signerEnd > offset+18 {
				signer := decodeDNSName(msg, offset+18, signerEnd)
				typeName := dnsTypeToString(typeCovered)
				rrsigRecords = append(rrsigRecords, fmt.Sprintf("RRSIG %s signed by %s", typeName, signer))
			}
		}

		offset += rdlength
	}

	return rrsigRecords, adFlag, nil
}

// extractRRSIGInfo extracts human-readable info from an RRSIG record
func extractRRSIGInfo(msg []byte, nameStart int, rdataStart int) string {
	if nameStart+10 > len(msg) {
		return ""
	}
	_, nameEnd := skipDNSName(msg, nameStart)
	if nameEnd <= nameStart || nameEnd+10 > len(msg) {
		return ""
	}
	// queryDNSSEC hands us buf[:n] out of a 4096-byte read buffer, so len and
	// cap only agree when the datagram is exactly 4096 bytes. Bound every read
	// below by len(msg) so an unchecked slice cannot read past the received
	// datagram and panic the probe worker.
	rdlength := int(binary.BigEndian.Uint16(msg[rdataStart-2 : rdataStart]))
	if rdlength < 18 || rdataStart+rdlength > len(msg) {
		return ""
	}
	offset := rdataStart
	typeCovered := binary.BigEndian.Uint16(msg[offset : offset+2])
	_, signerEnd := skipDNSName(msg, offset+18)
	if signerEnd > offset+18 {
		signer := decodeDNSName(msg, offset+18, signerEnd)
		return fmt.Sprintf("RRSIG %s by %s", dnsTypeToString(typeCovered), signer)
	}
	return ""
}

// dnsTypeToString converts a DNS type code to a human-readable string
func dnsTypeToString(t uint16) string {
	switch t {
	case 1:
		return "A"
	case 2:
		return "NS"
	case 5:
		return "CNAME"
	case 6:
		return "SOA"
	case 12:
		return "PTR"
	case 15:
		return "MX"
	case 16:
		return "TXT"
	case 28:
		return "AAAA"
	case 33:
		return "SRV"
	case 43:
		return "DS"
	case 46:
		return "RRSIG"
	case 47:
		return "NSEC"
	case 48:
		return "DNSKEY"
	default:
		return fmt.Sprintf("TYPE%d", t)
	}
}

// skipDNSName skips over a DNS-compressed name starting at offset.
// Returns the end offset of the name.
func skipDNSName(msg []byte, offset int) (int, int) {
	start := offset
	for offset < len(msg) {
		if msg[offset] == 0 {
			return start, offset + 1
		}
		if msg[offset]&0xC0 == 0xC0 {
			// Compression pointer
			return start, offset + 2
		}
		labelLen := int(msg[offset])
		offset += 1 + labelLen
	}
	return start, offset
}

// maxDNSPointerDepth caps compression-pointer indirection to prevent a
// malicious/spoofed response with a pointer loop from exhausting the stack.
const maxDNSPointerDepth = 32

// decodeDNSName decodes a DNS name from msg[start:end] into a human-readable string
func decodeDNSName(msg []byte, start, end int) string {
	return decodeDNSNameDepth(msg, start, end, 0)
}

func decodeDNSNameDepth(msg []byte, start, end, depth int) string {
	if depth > maxDNSPointerDepth {
		return ""
	}
	var parts []string
	offset := start
	for offset < end {
		if offset >= len(msg) {
			break
		}
		if msg[offset] == 0 {
			break
		}
		if msg[offset]&0xC0 == 0xC0 {
			// Follow compression pointer
			if offset+2 > len(msg) {
				break
			}
			ptr := int(binary.BigEndian.Uint16(msg[offset:offset+2])) & 0x3FFF
			if ptr < len(msg) {
				part := decodeDNSNameDepth(msg, ptr, findNameEnd(msg, ptr), depth+1)
				if part != "" {
					parts = append(parts, part)
				}
			}
			break
		}
		labelLen := int(msg[offset])
		offset++
		if offset+labelLen > len(msg) {
			break
		}
		parts = append(parts, string(msg[offset:offset+labelLen]))
		offset += labelLen
	}
	return strings.Join(parts, ".")
}

// findNameEnd finds the end of a DNS name starting at offset
func findNameEnd(msg []byte, offset int) int {
	for offset < len(msg) {
		if msg[offset] == 0 {
			return offset + 1
		}
		if msg[offset]&0xC0 == 0xC0 {
			return offset + 2
		}
		labelLen := int(msg[offset])
		offset += 1 + labelLen
	}
	return offset
}

// encodeDNSName encodes a domain name into DNS wire format
// maxDNSLabelLength is the label bound from RFC 1035 §2.3.4: DNS labels are
// 0..63 octets, and the 6-bit length octet cannot express anything larger.
const maxDNSLabelLength = 63

func encodeDNSName(name string) []byte {
	name = strings.TrimSuffix(name, ".")
	parts := strings.Split(name, ".")
	var result []byte
	for _, part := range parts {
		// DNS labels are 0..63 bytes per RFC 1035 §2.3.4, and the 6-bit
		// length octet cannot express a longer value. Clamp the label to
		// what it declares: the octet written must equal the number of
		// label bytes that follow it, otherwise every reader of this
		// buffer — findNameEnd, skipDNSName, decodeDNSNameDepth, and the
		// nameserver itself — walks into the middle of the label instead
		// of onto the next length octet. (A 64-byte label used to encode
		// with a 0x00 octet, terminating the name in mid-message.)
		if len(part) > maxDNSLabelLength {
			part = part[:maxDNSLabelLength]
		}
		result = append(result, byte(len(part)))
		result = append(result, part...)
	}
	result = append(result, 0) // Root label
	return result
}

// queryDNS asks nameserver one question and returns the answer records of that
// type. It serves what net.Resolver cannot do: SOA records, the CNAME record
// itself, and names that the resolver would answer from the hosts file.
func queryDNS(ctx context.Context, dial dnsDialFunc, nameserver, domain string, qtype dnsmessage.Type) ([]dnsmessage.ResourceBody, error) {
	reply, err := askDNS(ctx, dial, nameserver, domain, qtype)
	if err != nil {
		return nil, err
	}
	records := dnsAnswers(reply, qtype)
	if len(records) == 0 {
		return nil, &net.DNSError{Err: fmt.Sprintf("no %s record", strings.TrimPrefix(qtype.String(), "Type")), Name: domain, Server: nameserver, IsNotFound: true}
	}
	return records, nil
}

func dnsAnswers(reply *dnsmessage.Message, rtype dnsmessage.Type) []dnsmessage.ResourceBody {
	var records []dnsmessage.ResourceBody
	for _, answer := range reply.Answers {
		if answer.Header.Type == rtype {
			records = append(records, answer.Body)
		}
	}
	return records
}

func askDNS(ctx context.Context, dial dnsDialFunc, nameserver, domain string, qtype dnsmessage.Type) (*dnsmessage.Message, error) {
	name, err := dnsmessage.NewName(strings.TrimSuffix(domain, ".") + ".")
	if err != nil {
		return nil, fmt.Errorf("invalid domain name %q: %w", domain, err)
	}
	query := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: uint16(rand.Uint32()), RecursionDesired: true}, // #nosec G404 -- matched to a pinned nameserver, like net.Resolver
		Questions: []dnsmessage.Question{{Name: name, Type: qtype, Class: dnsmessage.ClassINET}},
	}
	packed, err := query.Pack()
	if err != nil {
		return nil, err
	}
	reply, err := exchangeDNS(ctx, dial, "udp", nameserver, packed, query.ID)
	if err == nil && reply.Truncated {
		reply, err = exchangeDNS(ctx, dial, "tcp", nameserver, packed, query.ID)
	}
	if err != nil {
		return nil, err
	}
	if reply.RCode != dnsmessage.RCodeSuccess {
		return nil, &net.DNSError{Err: strings.TrimPrefix(reply.RCode.String(), "RCode"), Name: domain, Server: nameserver, IsNotFound: reply.RCode == dnsmessage.RCodeNameError}
	}
	return reply, nil
}

// dnsDialFunc dials a network address under a context.
type dnsDialFunc = func(ctx context.Context, network, address string) (net.Conn, error)

// exchangeDNS sends one packed query and waits for the reply with its ID.
func exchangeDNS(ctx context.Context, dial dnsDialFunc, network, nameserver string, query []byte, id uint16) (*dnsmessage.Message, error) {
	conn, err := dial(ctx, network, nameserver)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stopDeadline, err := bindConnDeadline(ctx, conn, 5*time.Second)
	if err != nil {
		return nil, err
	}
	defer stopDeadline()

	if network == "tcp" {
		query = append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)
	}
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	for {
		var n int
		if network == "tcp" {
			var size [2]byte
			if _, err := io.ReadFull(conn, size[:]); err != nil {
				return nil, err
			}
			n, err = io.ReadFull(conn, buf[:binary.BigEndian.Uint16(size[:])])
		} else {
			n, err = conn.Read(buf)
		}
		if err != nil {
			return nil, err
		}
		var reply dnsmessage.Message
		if err := reply.Unpack(buf[:n]); err != nil {
			return nil, fmt.Errorf("invalid reply from %s: %w", nameserver, err)
		}
		if reply.ID == id && reply.Response {
			return &reply, nil
		}
	}
}

// resolve performs DNS resolution using a custom resolver
func (c *DNSChecker) resolve(ctx context.Context, domain, recordType, nameserver string) ([]string, error) {
	records, err := c.lookup(ctx, domain, recordType, nameserver)
	// net.Resolver names the system's nameserver in its errors, not the one
	// this check dialed.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.Server != "" {
		named := *dnsErr
		named.Server = nameserver
		return records, &named
	}
	return records, err
}

func (c *DNSChecker) lookup(ctx context.Context, domain, recordType, nameserver string) ([]string, error) {
	nameserver, err := normalizeNameserverAddress(nameserver)
	if err != nil {
		return nil, err
	}
	dnsDial := DefaultValidator.Load().WrapDialerContext((&net.Dialer{Timeout: 5 * time.Second}).DialContext)

	// Create resolver with custom nameserver. Preserve the resolver-requested
	// network so UDP truncation can fall back to TCP while still pinning the
	// configured nameserver to a validated literal IP.
	var asked atomic.Bool
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			asked.Store(true)
			return dnsDial(ctx, network, nameserver)
		},
	}

	switch recordType {
	case "A", "AAAA":
		network := "ip4"
		if recordType == "AAAA" {
			network = "ip6"
		}
		ips, err := resolver.LookupIP(ctx, network, domain)
		if err != nil {
			return nil, err
		}
		if !asked.Load() && net.ParseIP(domain) == nil {
			// The answer came from this machine's hosts file, which says
			// nothing about the nameserver.
			qtype := dnsmessage.TypeA
			if recordType == "AAAA" {
				qtype = dnsmessage.TypeAAAA
			}
			records, err := queryDNS(ctx, dnsDial, nameserver, domain, qtype)
			if err != nil {
				return nil, err
			}
			ips = ips[:0]
			for _, record := range records {
				switch r := record.(type) {
				case *dnsmessage.AResource:
					ips = append(ips, net.IP(r.A[:]))
				case *dnsmessage.AAAAResource:
					ips = append(ips, net.IP(r.AAAA[:]))
				}
			}
		}
		results := make([]string, len(ips))
		for i, ip := range ips {
			results[i] = ip.String()
		}
		return results, nil

	case "CNAME":
		// Resolver.LookupCNAME reports the name itself when it has no CNAME at
		// all, and either end of a longer chain, so ask for the record.
		records, err := queryDNS(ctx, dnsDial, nameserver, domain, dnsmessage.TypeCNAME)
		if err != nil {
			return nil, err
		}
		// Any later hop of a chain is accepted as an expected value too. The
		// target may have no address, as with DKIM and ACME delegations.
		if reply, err := askDNS(ctx, dnsDial, nameserver, domain, dnsmessage.TypeA); err == nil {
			records = append(records, dnsAnswers(reply, dnsmessage.TypeCNAME)...)
		}
		var results []string
		for _, record := range records {
			if r, ok := record.(*dnsmessage.CNAMEResource); ok && !slices.Contains(results, r.CNAME.String()) {
				results = append(results, r.CNAME.String())
			}
		}
		return results, nil

	case "SOA":
		records, err := queryDNS(ctx, dnsDial, nameserver, domain, dnsmessage.TypeSOA)
		if err != nil {
			return nil, err
		}
		results := make([]string, 0, len(records))
		for _, record := range records {
			if soa, ok := record.(*dnsmessage.SOAResource); ok {
				results = append(results, fmt.Sprintf("%s %s %d %d %d %d %d",
					soa.NS, soa.MBox, soa.Serial, soa.Refresh, soa.Retry, soa.Expire, soa.MinTTL))
			}
		}
		return results, nil

	case "MX":
		mxs, err := resolver.LookupMX(ctx, domain)
		if err != nil {
			return nil, err
		}
		results := make([]string, len(mxs))
		for i, mx := range mxs {
			results[i] = fmt.Sprintf("%d %s", mx.Pref, mx.Host)
		}
		return results, nil

	case "TXT":
		txts, err := resolver.LookupTXT(ctx, domain)
		if err != nil {
			return nil, err
		}
		return txts, nil

	case "NS":
		nss, err := resolver.LookupNS(ctx, domain)
		if err != nil {
			return nil, err
		}
		results := make([]string, len(nss))
		for i, ns := range nss {
			results[i] = ns.Host
		}
		return results, nil

	case "SRV":
		_, srvs, err := resolver.LookupSRV(ctx, "", "", domain)
		if err != nil {
			return nil, err
		}
		results := make([]string, len(srvs))
		for i, srv := range srvs {
			results[i] = fmt.Sprintf("%s:%d (priority=%d, weight=%d)",
				srv.Target, srv.Port, srv.Priority, srv.Weight)
		}
		return results, nil

	case "PTR":
		// Reverse lookup
		names, err := resolver.LookupAddr(ctx, domain)
		if err != nil {
			return nil, err
		}
		return names, nil

	default:
		return nil, fmt.Errorf("unsupported record type: %s", recordType)
	}
}
