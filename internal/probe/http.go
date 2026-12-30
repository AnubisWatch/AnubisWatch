package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// HTTPChecker implements HTTP/HTTPS health checks
type HTTPChecker struct {
	client         *http.Client
	transportCache map[string]*http.Transport
	cacheMu        sync.RWMutex
	cacheHits      atomic.Uint64
	cacheMisses    atomic.Uint64
}

// NewHTTPChecker creates a new HTTP checker
func NewHTTPChecker() *HTTPChecker {
	return &HTTPChecker{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		transportCache: make(map[string]*http.Transport),
	}
}

// Type returns the protocol identifier
func (c *HTTPChecker) Type() core.CheckType {
	return core.CheckHTTP
}

// Validate checks if the soul configuration is valid
func (c *HTTPChecker) Validate(soul *core.Soul) error {
	if soul.Target == "" {
		return configError("target", "target URL is required")
	}
	if !strings.HasPrefix(soul.Target, "http://") && !strings.HasPrefix(soul.Target, "https://") {
		return configError("target", "target must start with http:// or https://")
	}

	// SSRF protection - validate target URL
	if err := ValidateTarget(soul.Target); err != nil {
		return targetError("target", err)
	}

	// The answer to HEAD has no body.
	if h := soul.HTTP; h != nil && strings.EqualFold(h.Method, http.MethodHead) &&
		(h.BodyContains != "" || h.BodyRegex != "" || len(h.JSONPath) > 0 || h.JSONSchema != "") {
		return configError("http.method", "the answer to HEAD has no body to check; use GET")
	}

	// A pattern that does not compile can never match.
	if soul.HTTP != nil && soul.HTTP.BodyRegex != "" {
		if _, err := regexp.Compile(soul.HTTP.BodyRegex); err != nil {
			return configError("http.body_regex", err.Error())
		}
	}

	// Security warning for disabled TLS verification
	if soul.HTTP != nil && soul.HTTP.InsecureSkipVerify {
		slog.Warn("SECURITY WARNING: HTTP check has InsecureSkipVerify enabled. TLS certificate verification is disabled. This should only be used for testing, never in production.",
			"soul", soul.Name,
			"soul_id", soul.ID,
			"target", soul.Target)
	}

	return nil
}

// getTransport returns a cached transport or creates a new one based on soul config
func (c *HTTPChecker) getTransport(cfg *core.HTTPConfig, timeout time.Duration) *http.Transport {
	// Create cache key from relevant config options
	key := fmt.Sprintf("skip_verify=%t:timeout=%s", cfg.InsecureSkipVerify, timeout)

	// Check cache first
	c.cacheMu.RLock()
	if transport, ok := c.transportCache[key]; ok {
		c.cacheHits.Add(1)
		c.cacheMu.RUnlock()
		return transport
	}
	c.cacheMu.RUnlock()

	// Create new transport
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()

	// Double-check after acquiring write lock
	if transport, ok := c.transportCache[key]; ok {
		c.cacheHits.Add(1)
		return transport
	}

	c.cacheMisses.Add(1)

	// Auto-tune MaxIdleConnsPerHost based on cache size:
	// More unique configs = higher per-host limit to reuse connections
	cacheSize := len(c.transportCache) + 1
	idlePerHost := 10
	if cacheSize > 20 {
		idlePerHost = 20
	}
	if cacheSize > 50 {
		idlePerHost = 50
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			// G402 suppress: cfg.InsecureSkipVerify is gated by K7's
			// applySecurityGate at the engine level. The flag is
			// only honoured when the process was started with
			// --insecure-skip-verify (or ANUBIS_ALLOW_INSECURE_TLS=1).
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: cfg.InsecureSkipVerify, // #nosec G402 -- see K7 gate
		},
		// SSRF: load the active DefaultValidator on every dial via SafeDialContext
		// so cached transports immediately follow runtime SSRF policy updates.
		DialContext: SafeDialContext(&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}),
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: idlePerHost,
		MaxConnsPerHost:     idlePerHost * 2,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
		ReadBufferSize:      32 * 1024,
		WriteBufferSize:     32 * 1024,
	}

	c.transportCache[key] = transport
	return transport
}

// TransportCacheStats returns the transport cache hit/miss statistics
func (c *HTTPChecker) TransportCacheStats() (hits, misses uint64, hitRatio float64) {
	hits = c.cacheHits.Load()
	misses = c.cacheMisses.Load()
	total := hits + misses
	if total > 0 {
		hitRatio = float64(hits) / float64(total)
	}
	return hits, misses, hitRatio
}

var sensitiveResponseHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"set-cookie":          {},
	"www-authenticate":    {},
	"proxy-authenticate":  {},
	"x-api-key":           {},
	"x-auth-token":        {},
}

var sensitiveRedirectHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"x-api-key":           {},
	"x-auth-token":        {},
}

func isSensitiveResponseHeader(name string) bool {
	_, sensitive := sensitiveResponseHeaders[strings.ToLower(strings.TrimSpace(name))]
	return sensitive
}

func isSensitiveRedirectHeader(name string) bool {
	_, sensitive := sensitiveRedirectHeaders[strings.ToLower(strings.TrimSpace(name))]
	return sensitive
}

// isRedirect reports whether net/http would follow this status code.
func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

func safeRedirectTarget(u *url.URL) string {
	if u == nil {
		return ""
	}
	out := *u
	out.User = nil
	out.RawQuery = ""
	out.Fragment = ""
	return out.String()
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func (c *HTTPChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	cfg := soul.HTTP
	if cfg == nil {
		cfg = &core.HTTPConfig{
			Method:      "GET",
			ValidStatus: []int{200},
		}
	}

	method := strings.ToUpper(cfg.Method)
	if method == "" {
		method = "GET"
	}

	// Build request
	var body io.Reader
	if cfg.Body != "" {
		body = strings.NewReader(cfg.Body)
	}

	req, err := http.NewRequestWithContext(ctx, method, soul.Target, body)
	if err != nil {
		return failJudgment(soul, fmt.Errorf("failed to create request: %w", err)), nil
	}

	// Set headers
	for k, v := range cfg.Headers {
		if strings.EqualFold(strings.TrimSpace(k), "Host") {
			req.Host = v // net/http ignores a Host entry in Header
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "AnubisWatch/1.0 (The Judgment Never Sleeps)")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "*/*")
	}

	// Get cached transport and create client
	// Each check opens its own connection: one kept from an earlier check would
	// hide that the service accepts no new ones or has another certificate.
	transport := c.getTransport(cfg, soul.Timeout.Duration).Clone()
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   soul.Timeout.Duration,
	}

	// Use shared cookie jar if provided (for journey cookie persistence)
	if jar, ok := cfg.CookieJar.(http.CookieJar); ok && jar != nil {
		client.Jar = jar
	}

	// Handle redirects with SSRF validation. net/http preserves custom headers
	// across redirects, including across origins; explicitly remove credentials
	// whenever the redirect crosses an origin boundary.
	redirectChain := make([]string, 0, cfg.MaxRedirects)
	if !cfg.FollowRedirects {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	} else {
		maxRedir := cfg.MaxRedirects
		if maxRedir == 0 {
			maxRedir = 10 // default max
		}
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedir {
				return fmt.Errorf("stopped after %d redirects", maxRedir)
			}
			// SSRF check on every redirect target.
			if err := ValidateTarget(req.URL.String()); err != nil {
				return fmt.Errorf("redirect target blocked by SSRF: %w", err)
			}
			if len(via) > 0 && !sameOrigin(via[len(via)-1].URL, req.URL) {
				for name := range req.Header {
					if isSensitiveRedirectHeader(name) {
						req.Header.Del(name)
					}
				}
				req.SetBasicAuth("", "")
				req.Header.Del("Authorization")
			}
			redirectChain = append(redirectChain, safeRedirectTarget(req.URL))
			return nil
		}
	}

	// Execute request
	start := time.Now()
	resp, err := client.Do(req)
	duration := time.Since(start)

	if err != nil {
		return failJudgment(soul, fmt.Errorf("request failed: %w", err)), nil
	}
	defer resp.Body.Close()

	// Read body (limited to maxReadSize). One byte past the limit is read so an
	// oversized response is detected rather than silently truncated: the
	// assertions below run against what was read, so a body larger than the cap
	// would otherwise fail a body assertion for a reason that belongs to this
	// check's read limit rather than to the server.
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxReadSize+1))
	if err != nil {
		return failJudgment(soul, fmt.Errorf("failed to read body: %w", err)), nil
	}
	bodyTruncated := len(bodyBytes) > maxReadSize
	if bodyTruncated {
		bodyBytes = bodyBytes[:maxReadSize]
	}

	// Journey checks are not persisted by the probe engine and need the raw
	// response briefly for extraction. Scheduled/API checks have no cookie jar
	// and keep only non-sensitive metadata.
	captureResponseMaterial := cfg.CookieJar != nil

	// Build judgment
	judgment := &core.Judgment{
		ID:         core.GenerateID(),
		SoulID:     soul.ID,
		Timestamp:  time.Now().UTC(),
		Duration:   duration,
		StatusCode: resp.StatusCode,
		Details: &core.JudgmentDetails{
			ResponseHeaders: make(map[string]string),
			RedirectChain:   redirectChain,
		},
	}

	// Persist only non-sensitive response metadata. Assertions are evaluated
	// against the live response below, so credentials never need to enter the
	// durable judgment object.
	//
	// A header may repeat -- Set-Cookie does, once per cookie -- and http.Header
	// keeps every value. Persisting only v[0] dropped the rest, so a journey
	// extracting a cookie that was not first received an empty variable. The
	// values are joined in a form their consumers can still parse: Set-Cookie is
	// a ";"-separated list of name=value pairs, so its values are joined with
	// "; ", while other headers use the standard ", " fold.
	for k, v := range resp.Header {
		if len(v) == 0 || (!captureResponseMaterial && isSensitiveResponseHeader(k)) {
			continue
		}
		sep := ", "
		if strings.EqualFold(k, "Set-Cookie") {
			sep = "; "
		}
		judgment.Details.ResponseHeaders[k] = strings.Join(v, sep)
	}
	if captureResponseMaterial {
		judgment.Details.ResponseBody = string(bodyBytes)
	}

	// Extract TLS info
	if resp.TLS != nil {
		judgment.TLSInfo = extractTLSInfo(resp.TLS)
	}

	// Run assertions using extracted helper
	assertions, allPassed := c.evaluateAssertions(cfg, bodyBytes, resp, duration)

	// The response was larger than this check reads and a body assertion failed
	// on the part that was read. Say so, instead of letting the
	// truncated prefix read as the server's failure: the gRPC check reports the
	// same condition explicitly ("response exceeds %d bytes").
	if bodyTruncated && bodyAssertionFailed(assertions) {
		assertions = append(assertions, core.AssertionResult{
			Type:     "response_body_size",
			Expected: fmt.Sprintf("<= %d bytes", maxReadSize),
			Actual:   fmt.Sprintf("> %d bytes (read limit reached)", maxReadSize),
			Passed:   false,
		})
	}

	// Handle feather (performance budget) - marks as degraded if exceeded
	if cfg.Feather.Duration > 0 {
		withinBudget := duration <= cfg.Feather.Duration
		assertions = append(assertions, core.AssertionResult{
			Type:     "feather",
			Expected: cfg.Feather.String(),
			Actual:   duration.String(),
			Passed:   withinBudget,
		})
		if !withinBudget && allPassed {
			// Mark as degraded, not dead
			judgment.Status = core.SoulDegraded
			judgment.Message = fmt.Sprintf("HTTP %d in %s (exceeds feather %s)",
				resp.StatusCode, duration.Round(time.Millisecond), cfg.Feather.Duration)
		}
	}

	judgment.Details.Assertions = assertions

	// Determine final status
	if judgment.Status == "" {
		if allPassed {
			judgment.Status = core.SoulAlive
			judgment.Message = fmt.Sprintf("HTTP %d in %s", resp.StatusCode, duration.Round(time.Millisecond))
		} else {
			judgment.Status = core.SoulDead
			// Build failure message
			var failures []string
			for _, a := range assertions {
				switch {
				case a.Passed:
				case a.Type == "status_code":
					// Name the code that came back: it is the reason.
					expected := strings.ReplaceAll(strings.Trim(a.Expected, "[]"), " ", ", ")
					failure := fmt.Sprintf("HTTP %s, expected %s", a.Actual, expected)
					if location, err := resp.Location(); err == nil && !cfg.FollowRedirects && isRedirect(resp.StatusCode) {
						failure += fmt.Sprintf(" (redirects to %s, but this check does not follow redirects)", safeRedirectTarget(location))
					}
					failures = append(failures, failure)
				case a.Type == "json_schema" && a.Actual != "invalid":
					failures = append(failures, a.Type+": "+a.Actual)
				default:
					failures = append(failures, a.Type+": expected "+a.Expected)
				}
			}
			judgment.Message = strings.Join(failures, "; ")
		}
	}

	return judgment, nil
}

// bodyAssertionFailed reports whether an assertion about the body failed.
func bodyAssertionFailed(assertions []core.AssertionResult) bool {
	return slices.ContainsFunc(assertions, func(a core.AssertionResult) bool {
		switch a.Type {
		case "body_contains", "body_regex", "json_path", "json_schema":
			return !a.Passed
		}
		return false
	})
}

// evaluateAssertions runs all HTTP check assertions and returns the results.
// Extracted from Judge() to improve readability and testability.
func (c *HTTPChecker) evaluateAssertions(cfg *core.HTTPConfig, bodyBytes []byte, resp *http.Response, duration time.Duration) ([]core.AssertionResult, bool) {
	assertions := make([]core.AssertionResult, 0)
	allPassed := true

	// 1. Status code assertion
	if len(cfg.ValidStatus) > 0 {
		statusOK := false
		for _, s := range cfg.ValidStatus {
			if resp.StatusCode == s {
				statusOK = true
				break
			}
		}
		assertions = append(assertions, core.AssertionResult{
			Type:     "status_code",
			Expected: fmt.Sprintf("%v", cfg.ValidStatus),
			Actual:   fmt.Sprintf("%d", resp.StatusCode),
			Passed:   statusOK,
		})
		if !statusOK {
			allPassed = false
		}
	}

	// 2. Body contains assertion
	if cfg.BodyContains != "" {
		contains := strings.Contains(string(bodyBytes), cfg.BodyContains)
		assertions = append(assertions, core.AssertionResult{
			Type:     "body_contains",
			Expected: cfg.BodyContains,
			Actual:   boolToString(contains, "matched", "not matched"),
			Passed:   contains,
		})
		if !contains {
			allPassed = false
		}
	}

	// 3. Body regex assertion
	if cfg.BodyRegex != "" {
		re, err := regexp.Compile(cfg.BodyRegex)
		matched := err == nil && re.Match(bodyBytes)
		assertions = append(assertions, core.AssertionResult{
			Type:     "body_regex",
			Expected: cfg.BodyRegex,
			Actual:   boolToString(matched, "matched", "not matched"),
			Passed:   matched,
		})
		if !matched {
			allPassed = false
		}
	}

	// 4. JSON path assertions
	if cfg.JSONPath != nil {
		for path, expected := range cfg.JSONPath {
			actual, found := extractJSONPathValue(bodyBytes, path)
			passed := found && actual == expected
			assertions = append(assertions, core.AssertionResult{
				Type:     "json_path",
				Expected: path,
				Actual:   boolToString(passed, "matched", "not matched"),
				Passed:   passed,
			})
			if !passed {
				allPassed = false
			}
		}
	}

	// 5. JSON schema assertion
	if cfg.JSONSchema != "" {
		passed := validateJSONSchema(bodyBytes, cfg.JSONSchema, cfg.JSONSchemaStrict)
		actual := boolToString(passed, "valid", "invalid")
		if keyword := unsupportedSchemaKeyword(cfg.JSONSchema); keyword != "" {
			actual = fmt.Sprintf("schema keyword %q is not supported", keyword)
		}
		assertions = append(assertions, core.AssertionResult{
			Type:     "json_schema",
			Expected: "valid",
			Actual:   actual,
			Passed:   passed,
		})
		if !passed {
			allPassed = false
		}
	}

	// 6. Response header assertions
	if cfg.ResponseHeaders != nil {
		for headerName, expectedValue := range cfg.ResponseHeaders {
			actualValue := resp.Header.Get(headerName)
			passed := len(resp.Header.Values(headerName)) > 0 && actualValue == expectedValue
			assertions = append(assertions, core.AssertionResult{
				Type:     "response_header",
				Expected: headerName,
				Actual:   boolToString(passed, "matched", "not matched"),
				Passed:   passed,
			})
			if !passed {
				allPassed = false
			}
		}
	}

	// 7. Performance budget (Feather of Ma'at) - handled separately by caller

	return assertions, allPassed
}

// extractTLSInfo extracts TLS information from connection state
func extractTLSInfo(state *tls.ConnectionState) *core.TLSInfo {
	if state == nil {
		return nil
	}
	info := &core.TLSInfo{
		Protocol:    tlsVersionString(state.Version),
		CipherSuite: tls.CipherSuiteName(state.CipherSuite),
	}

	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		info.Issuer = cert.Issuer.CommonName
		info.Subject = cert.Subject.CommonName
		info.SANs = cert.DNSNames
		info.NotBefore = cert.NotBefore
		info.NotAfter = cert.NotAfter
		info.DaysUntilExpiry = int(time.Until(cert.NotAfter).Hours() / 24)
		info.KeyType = cert.PublicKeyAlgorithm.String()
		info.ChainLength = len(state.PeerCertificates)
		info.ChainValid = len(state.VerifiedChains) > 0
		info.OCSPStapled = len(state.OCSPResponse) > 0
	}

	return info
}

func tlsVersionString(v uint16) string {
	switch v {
	case tls.VersionTLS10:
		return "TLS1.0"
	case tls.VersionTLS11:
		return "TLS1.1"
	case tls.VersionTLS12:
		return "TLS1.2"
	case tls.VersionTLS13:
		return "TLS1.3"
	default:
		return fmt.Sprintf("0x%04x", v)
	}
}

// decimalParts represents a decoded JSON number as digits times a power of
// ten. Keeping the exponent separate avoids expanding tiny or large numbers.
func decimalParts(raw string) (string, int) {
	mantissa, exp, _ := strings.Cut(strings.ToLower(raw), "e")
	power, err := strconv.Atoi(exp)
	if exp != "" && (err != nil || power > 1<<30 || power < -(1<<30)) {
		return raw, -1
	}
	whole, fraction, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0", 0
	}
	trimmed := strings.TrimRight(digits, "0")
	power += len(digits) - len(trimmed) - len(fraction)
	if strings.HasPrefix(mantissa, "-") {
		trimmed = "-" + trimmed
	}
	return trimmed, power
}

func equalDecimal(a, b string) bool {
	left, lp := decimalParts(a)
	right, rp := decimalParts(b)
	return left == right && lp == rp
}

// jsonPathIndex matches the array index in "items[0].id".
var jsonPathIndex = regexp.MustCompile(`\[(\d+)\]`)

// extractJSONPathValue distinguishes failed extraction from an empty string value.
func extractJSONPathValue(data []byte, path string) (string, bool) {
	// Strip leading "$"
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(jsonPathIndex.ReplaceAllString(path, ".$1"), ".")

	if path == "" {
		return "", false
	}

	parts := strings.Split(path, ".")

	var current interface{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&current); err != nil {
		return "", false
	}
	var trailing interface{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", false
	}

	for _, part := range parts {
		if part == "" {
			return "", false
		}

		switch v := current.(type) {
		case map[string]interface{}:
			val, ok := v[part]
			if !ok {
				return "", false
			}
			current = val
		case []interface{}:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return "", false
			}
			current = v[i]
		default:
			return "", false
		}
	}

	// Convert to string
	switch v := current.(type) {
	case string:
		return v, true
	case json.Number:
		if !strings.ContainsAny(v.String(), ".eE") {
			return v.String(), true
		}
		number, err := v.Float64()
		if err != nil {
			return "", false
		}
		formatted := fmt.Sprintf("%g", number)
		if number == float64(int64(number)) {
			formatted = fmt.Sprintf("%d", int64(number))
		}
		if !equalDecimal(formatted, v.String()) {
			return v.String(), true
		}
		return formatted, true
	case bool:
		return fmt.Sprintf("%t", v), true
	case nil:
		return "null", true
	default:
		b, _ := json.Marshal(v)
		return string(b), true
	}
}

// supportedSchemaKeywords lists the JSON Schema keywords validateNode can
// evaluate. A schema using any other constraint must not be treated as satisfied:
// ignoring an unknown keyword silently drops part of the operator's assertion and
// turns the check into one that cannot fail, which is the opposite of what a
// monitoring assertion is for.
var supportedSchemaKeywords = map[string]bool{
	"type":       true,
	"required":   true,
	"properties": true,
	"enum":       true,
}

// schemaAnnotations lists the keywords that describe a schema and constrain
// nothing.
var schemaAnnotations = map[string]bool{
	"$schema": true, "$id": true, "$comment": true, "title": true, "description": true,
	"default": true, "examples": true, "deprecated": true, "readOnly": true, "writeOnly": true,
}

// unsupportedKeyword returns a keyword this validator does not implement,
// searching the schema and those nested under "properties", or "".
func unsupportedKeyword(schema map[string]interface{}) string {
	for _, key := range slices.Sorted(maps.Keys(schema)) {
		if schemaAnnotations[key] {
			continue
		}
		if !supportedSchemaKeywords[key] {
			return key
		}
		if !validConstraint(key, schema[key]) {
			return key
		}
		if key != "properties" {
			continue
		}
		props, ok := schema[key].(map[string]interface{})
		if !ok {
			return key
		}
		for _, name := range slices.Sorted(maps.Keys(props)) {
			subSchema, ok := props[name].(map[string]interface{})
			if !ok {
				return key + "." + name
			}
			if keyword := unsupportedKeyword(subSchema); keyword != "" {
				return keyword
			}
		}
	}
	return ""
}

// validConstraint reports whether a keyword's value can constrain anything: a
// mistyped one would otherwise be skipped and let every response pass.
func validConstraint(key string, value any) bool {
	list, isList := value.([]any)
	switch key {
	case "type":
		if !isList {
			list = []any{value}
		}
		for _, name := range list {
			switch name {
			case "number", "integer", "string", "boolean", "array", "object", "null":
			default:
				return false
			}
		}
		return len(list) > 0
	case "required":
		return isList && !slices.ContainsFunc(list, func(name any) bool {
			_, ok := name.(string)
			return !ok
		})
	case "enum":
		return len(list) > 0
	}
	return true
}

func unsupportedSchemaKeyword(schema string) string {
	var schemaObj map[string]interface{}
	if json.Unmarshal([]byte(schema), &schemaObj) != nil {
		return ""
	}
	return unsupportedKeyword(schemaObj)
}

// validateJSONSchema validates JSON against a schema (simplified implementation)
func validateJSONSchema(data []byte, schema string, strict bool) bool {
	var schemaObj map[string]interface{}
	if !decodeSchemaJSON([]byte(schema), &schemaObj) || schemaObj == nil {
		return false
	}
	if unsupportedKeyword(schemaObj) != "" {
		return false
	}

	var dataObj interface{}
	if !decodeSchemaJSON(data, &dataObj) {
		return false
	}

	return validateNode(dataObj, schemaObj, strict)
}

func decodeSchemaJSON(data []byte, out any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var trailing any
	return decoder.Decode(out) == nil && decoder.Decode(&trailing) == io.EOF
}

// Compare numeric values exactly, including nested array and object members.
func equalSchemaValue(actual, allowed any) bool {
	switch a := actual.(type) {
	case json.Number:
		b, ok := allowed.(json.Number)
		return ok && equalDecimal(a.String(), b.String())
	case []any:
		b, ok := allowed.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i, v := range a {
			if !equalSchemaValue(v, b[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := allowed.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, v := range a {
			other, found := b[k]
			if !found || !equalSchemaValue(v, other) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(actual, allowed)
	}
}

func validateNode(data interface{}, schema map[string]interface{}, strict bool) bool {
	// Type validation
	if expectedType, ok := schema["type"].(string); ok {
		if !matchesType(data, expectedType) {
			return false
		}
	} else if types, ok := schema["type"].([]any); ok && !slices.ContainsFunc(types, func(name any) bool {
		expected, _ := name.(string)
		return matchesType(data, expected)
	}) {
		return false
	}

	// Required fields
	if required, ok := schema["required"].([]interface{}); ok {
		obj, isObj := data.(map[string]interface{})
		if !isObj {
			return false
		}
		for _, r := range required {
			if key, isStr := r.(string); isStr {
				if _, exists := obj[key]; !exists {
					return false
				}
			}
		}
	}

	// Properties validation
	if props, ok := schema["properties"].(map[string]interface{}); ok {
		obj, isObj := data.(map[string]interface{})
		if !isObj {
			return false
		}
		for key, propSchema := range props {
			if val, exists := obj[key]; exists {
				if ps, isMap := propSchema.(map[string]interface{}); isMap {
					if !validateNode(val, ps, strict) {
						return false
					}
				}
			}
		}
	}

	// Enum validation
	if enum, ok := schema["enum"].([]interface{}); ok {
		matched := false
		for _, allowed := range enum {
			if equalSchemaValue(data, allowed) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	// Strict mode: check for additional properties
	if strict {
		if props, ok := schema["properties"].(map[string]interface{}); ok {
			obj, isObj := data.(map[string]interface{})
			if isObj {
				for key := range obj {
					if _, allowed := props[key]; !allowed {
						return false
					}
				}
			}
		}
	}

	return true
}

func matchesType(data interface{}, expectedType string) bool {
	switch expectedType {
	case "object":
		_, ok := data.(map[string]interface{})
		return ok
	case "array":
		_, ok := data.([]interface{})
		return ok
	case "string":
		_, ok := data.(string)
		return ok
	case "number":
		if _, ok := data.(json.Number); ok {
			return true
		}
		_, ok := data.(float64)
		return ok
	case "integer":
		if n, ok := data.(json.Number); ok {
			_, power := decimalParts(n.String())
			return power >= 0
		}
		if f, ok := data.(float64); ok {
			return f == float64(int64(f))
		}
		return false
	case "boolean":
		_, ok := data.(bool)
		return ok
	case "null":
		return data == nil
	}
	return true
}
