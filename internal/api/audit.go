package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// AuditEvent represents a security audit event
type AuditEvent struct {
	Timestamp time.Time       `json:"timestamp"`
	EventType string          `json:"event_type"`
	UserID    string          `json:"user_id,omitempty"`
	IPAddress string          `json:"ip_address"`
	UserAgent string          `json:"user_agent,omitempty"`
	Resource  string          `json:"resource"`
	Action    string          `json:"action"`
	Status    string          `json:"status"`
	Details   json.RawMessage `json:"details,omitempty"`
	RequestID string          `json:"request_id"`
}

// AuditLogger handles security audit logging
type AuditLogger struct {
	logger   *slog.Logger
	backend  AuditBackend
	buffer   chan *AuditEvent
	shutdown chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// AuditBackend defines the interface for audit log storage
type AuditBackend interface {
	Write(event *AuditEvent) error
	Query(filter AuditFilter) ([]*AuditEvent, error)
}

// AuditFilter for querying audit logs
type AuditFilter struct {
	StartTime  time.Time
	EndTime    time.Time
	EventTypes []string
	UserID     string
	Resource   string
	Action     string
	Status     string
	Limit      int
}

// NewAuditLogger creates a new audit logger
func NewAuditLogger(logger *slog.Logger, backend AuditBackend) *AuditLogger {
	al := &AuditLogger{
		logger:   logger,
		backend:  backend,
		buffer:   make(chan *AuditEvent, 1000),
		shutdown: make(chan struct{}),
	}

	// Start background writer
	al.wg.Add(1)
	go al.writeLoop()

	return al
}

// Log records an audit event
func (al *AuditLogger) Log(eventType, userID, resource, action, status string, details any) {
	event := &AuditEvent{
		Timestamp: time.Now().UTC(),
		EventType: eventType,
		UserID:    userID,
		Resource:  resource,
		Action:    action,
		Status:    status,
		RequestID: generateRequestID(),
	}

	if details != nil {
		data, _ := json.Marshal(details)
		event.Details = data
	}

	if al.buffer == nil {
		if al.backend != nil {
			if err := al.backend.Write(event); err != nil {
				al.logger.Error("audit backend write failed", "err", err)
			}
		}
		return
	}
	select {
	case al.buffer <- event:
		// Buffered successfully
	default:
		// Buffer full, log directly (may block)
		al.logger.Warn("Audit buffer full, logging synchronously",
			"event_type", eventType,
			"resource", resource,
			"action", action)
		if al.backend != nil {
			if err := al.backend.Write(event); err != nil {
				al.logger.Warn("audit backend write failed", "err", err)
			}
		}
	}
}

// LogRequest logs an HTTP request
func (al *AuditLogger) LogRequest(r *http.Request, userID string, status int, duration time.Duration, requestIDs ...string) {
	eventType := "http_request"
	action := r.Method
	resource := r.URL.Path
	statusStr := "success"
	if status >= 400 {
		statusStr = "failure"
	}

	details := map[string]any{
		"method":       r.Method,
		"path":         r.URL.Path,
		"query":        sanitizeQueryString(r.URL.RawQuery),
		"status_code":  status,
		"duration_ms":  duration.Milliseconds(),
		"content_type": r.Header.Get("Content-Type"),
		// The referer is a URL supplied by the same client, and after the OIDC
		// callback the browser's address bar -- which same-origin requests send in
		// full -- is /api/v1/auth/oidc/callback?code=...&state=... . It carries the
		// same class of parameters as the request query above, so it gets the same
		// masking instead of being stored verbatim.
		"referer": sanitizeURL(r.Header.Get("Referer")),
	}

	requestID := r.Header.Get("X-Request-ID")
	if len(requestIDs) > 0 && requestIDs[0] != "" {
		requestID = requestIDs[0]
	}
	if requestID == "" {
		requestID = generateRequestID()
	}
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	encoded, _ := json.Marshal(details)
	event := &AuditEvent{Timestamp: time.Now().UTC(), EventType: eventType, UserID: userID,
		IPAddress: peer, UserAgent: r.UserAgent(), Resource: resource, Action: action,
		Status: statusStr, RequestID: requestID, Details: encoded}
	if al.buffer != nil {
		select {
		case al.buffer <- event:
			return
		default:
		}
	}
	if al.backend != nil {
		if err := al.backend.Write(event); err != nil {
			al.logger.Error("audit backend write failed", "err", err)
		}
	}
}

// LogAuth logs authentication events
func (al *AuditLogger) LogAuth(userID, ipAddress, action, status string, details map[string]any) {
	event := &AuditEvent{
		Timestamp: time.Now().UTC(),
		EventType: "authentication",
		UserID:    userID,
		IPAddress: ipAddress,
		Resource:  "auth",
		Action:    action,
		Status:    status,
		RequestID: generateRequestID(),
	}

	if details != nil {
		data, _ := json.Marshal(details)
		event.Details = data
	}

	select {
	case al.buffer <- event:
	default:
		if al.backend != nil {
			if err := al.backend.Write(event); err != nil {
				al.logger.Warn("audit backend write failed", "err", err)
			}
		}
	}
}

// LogSecurity logs security-related events
func (al *AuditLogger) LogSecurity(eventType, userID, resource, action string, severity string, details map[string]any) {
	status := "detected"
	if severity == "critical" {
		status = "blocked"
	}

	al.Log(eventType, userID, resource, action, status, details)

	// Also log to main logger for immediate visibility
	al.logger.Warn("Security event detected",
		"event_type", eventType,
		"user_id", userID,
		"resource", resource,
		"action", action,
		"severity", severity,
	)
}

// writeLoop processes audit events asynchronously
func (al *AuditLogger) writeLoop() {
	defer al.wg.Done()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	batch := make([]*AuditEvent, 0, 100)

	for {
		select {
		case event := <-al.buffer:
			batch = append(batch, event)
			if len(batch) >= 100 {
				al.flush(batch)
				batch = batch[:0]
			}

		case <-ticker.C:
			if len(batch) > 0 {
				al.flush(batch)
				batch = batch[:0]
			}

		case <-al.shutdown:
			// Flush remaining events
		flushLoop:
			for len(al.buffer) > 0 {
				select {
				case event := <-al.buffer:
					batch = append(batch, event)
					if len(batch) >= 100 {
						al.flush(batch)
						batch = batch[:0]
					}
				default:
					break flushLoop
				}
			}
			if len(batch) > 0 {
				al.flush(batch)
			}
			return
		}
	}
}

// flush writes a batch of events to the backend
func (al *AuditLogger) flush(events []*AuditEvent) {
	if al.backend == nil {
		return
	}

	for _, event := range events {
		if err := al.backend.Write(event); err != nil {
			al.logger.Error("Failed to write audit event",
				"error", err,
				"event_type", event.EventType)
		}
	}
}

// Stop gracefully shuts down the audit logger
func (al *AuditLogger) Stop() {
	al.stopOnce.Do(func() {
		close(al.shutdown)
	})
	al.wg.Wait()
}

// Query retrieves audit events based on filter
func (al *AuditLogger) Query(filter AuditFilter) ([]*AuditEvent, error) {
	if al.backend == nil {
		return nil, fmt.Errorf("no audit backend configured")
	}
	return al.backend.Query(filter)
}

// generateRequestID creates a unique request identifier
func generateRequestID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err == nil {
		return fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
	}
	nano := time.Now().UnixNano()
	return fmt.Sprintf("%d-%x", nano, nano)
}

// contextKey is used for type-safe context keys
type contextKey string

const userContextKey contextKey = "user"

// WithUser adds a user to the context
func WithUser(ctx context.Context, user *User) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

// UserFromContext retrieves a user from the context
func UserFromContext(ctx context.Context) (*User, bool) {
	if ctx == nil {
		return nil, false
	}
	user, ok := ctx.Value(userContextKey).(*User)
	return user, ok
}

// AuditMiddleware creates an HTTP middleware for audit logging
func AuditMiddleware(auditLogger *AuditLogger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Wrap response writer to capture status code
			wrapped := &responseRecorder{ResponseWriter: w, statusCode: http.StatusOK}

			// Extract user ID from context if available
			userID := ""
			if user, ok := UserFromContext(r.Context()); ok {
				userID = user.ID
			}

			next.ServeHTTP(wrapped, r)

			duration := time.Since(start)
			auditLogger.LogRequest(r, userID, wrapped.statusCode, duration)
		})
	}
}

// responseRecorder wraps http.ResponseWriter to capture status code
type responseRecorder struct {
	http.ResponseWriter
	statusCode int
	written    bool
}

func (rr *responseRecorder) WriteHeader(code int) {
	if !rr.written {
		// Informational responses do not commit the final status, except 101.
		if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
			rr.ResponseWriter.WriteHeader(code)
			return
		}
		rr.statusCode = code
		rr.written = true
		rr.ResponseWriter.WriteHeader(code)
	}
}

func (rr *responseRecorder) Write(p []byte) (int, error) {
	if !rr.written {
		rr.WriteHeader(http.StatusOK)
	}
	return rr.ResponseWriter.Write(p)
}

// SecurityEvent types
const (
	EventTypeAuthSuccess    = "auth_success"
	EventTypeAuthFailure    = "auth_failure"
	EventTypeAuthLogout     = "auth_logout"
	EventTypeAccessDenied   = "access_denied"
	EventTypeRateLimited    = "rate_limited"
	EventTypeSuspicious     = "suspicious_activity"
	EventTypeInjection      = "injection_attempt"
	EventTypePrivEscalation = "privilege_escalation"
	EventTypeDataExport     = "data_export"
	EventTypeConfigChange   = "config_change"
	EventTypeSoulCreate     = "soul_create"
	EventTypeSoulUpdate     = "soul_update"
	EventTypeSoulDelete     = "soul_delete"
)

// AuditEventLogger interface for dependency injection
type AuditEventLogger interface {
	Log(eventType, userID, resource, action, status string, details any)
	LogRequest(r *http.Request, userID string, status int, duration time.Duration)
	LogAuth(userID, ipAddress, action, status string, details map[string]any)
	LogSecurity(eventType, userID, resource, action string, severity string, details map[string]any)
}

// Constant-time comparison to prevent timing attacks
func ConstantTimeCompare(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// SanitizeInput removes potentially dangerous characters
func SanitizeInput(input string) string {
	// Remove null bytes
	sanitized := strings.ReplaceAll(input, "\x00", "")

	// Remove control characters except newline and tab
	result := make([]rune, 0, len(sanitized))
	for _, r := range sanitized {
		if r == '\n' || r == '\t' || (r >= 32 && r < 127) || r > 127 {
			result = append(result, r)
		}
	}

	return string(result)
}

// ValidateSecureHeaders checks for required security headers in response
func ValidateSecureHeaders(headers http.Header) []string {
	issues := []string{}

	required := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"X-XSS-Protection":       "1; mode=block",
	}

	for header, expected := range required {
		value := headers.Get(header)
		if value == "" {
			issues = append(issues, fmt.Sprintf("Missing %s header", header))
		} else if value != expected {
			issues = append(issues, fmt.Sprintf("Invalid %s header: got %q, want %q", header, value, expected))
		}
	}

	return issues
}

// structuredAuditBackend sends sanitized security events to the configured log sink.
// Production log retention is owned by that sink, like other application logs.
type structuredAuditBackend struct{ logger *slog.Logger }

func (b *structuredAuditBackend) Write(event *AuditEvent) error {
	// Audit retention is independent of the operational verbosity setting.
	// Calling the configured handler directly preserves its sink and attributes
	// while avoiding Info events being dropped by an operational Warn/Error gate.
	record := slog.NewRecord(event.Timestamp, slog.LevelInfo, "security_audit", 0)
	record.Add("event_type", event.EventType, "user_id", event.UserID, "ip_address", event.IPAddress, "user_agent", event.UserAgent, "resource", event.Resource, "action", event.Action, "status", event.Status, "request_id", event.RequestID, "details", event.Details)
	return b.logger.Handler().Handle(context.Background(), record)
}
func (b *structuredAuditBackend) Query(AuditFilter) ([]*AuditEvent, error) {
	return nil, fmt.Errorf("query audit events through the configured log sink")
}

// Unwrap preserves ResponseController access to streaming and upgrade features.
func (rr *responseRecorder) Unwrap() http.ResponseWriter { return rr.ResponseWriter }

func (rr *responseRecorder) Flush() {
	if !rr.written {
		rr.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(rr.ResponseWriter).Flush()
}
func (rr *responseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(rr.ResponseWriter).Hijack()
}
