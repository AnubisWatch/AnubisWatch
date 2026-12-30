package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const redactedSecretValue = "[REDACTED]"

var secretFieldNames = map[string]struct{}{
	"password":        {},
	"pass":            {},
	"secret":          {},
	"token":           {},
	"auth_token":      {},
	"bot_token":       {},
	"api_key":         {},
	"integration_key": {},
	"webhook_url":     {},
}

var secretContainerNames = map[string]struct{}{
	"headers":  {},
	"metadata": {},
	"auth":     {},
	"config":   {},
}

type soulMonitorDTO struct {
	*redactedSoulDTO
	Status    string      `json:"status"`
	LastCheck interface{} `json:"last_check,omitempty"`
	Latency   int64       `json:"latency,omitempty"`
	// Flapping mirrors the latest judgment's flap flag (see core/flap.go);
	// it is a flag beside status so status values stay unchanged.
	Flapping bool `json:"flapping"`
}

type redactedSoulDTO struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspace_id"`
	Name        string            `json:"name"`
	Type        core.CheckType    `json:"type"`
	Target      string            `json:"target"`
	Weight      core.Duration     `json:"weight"`
	Timeout     core.Duration     `json:"timeout"`
	Enabled     bool              `json:"enabled"`
	Tags        []string          `json:"tags,omitempty"`
	Regions     []string          `json:"regions,omitempty"`
	Region      string            `json:"region,omitempty"`
	HTTP        map[string]any    `json:"http,omitempty"`
	TCP         map[string]any    `json:"tcp,omitempty"`
	UDP         map[string]any    `json:"udp,omitempty"`
	DNS         *core.DNSConfig   `json:"dns,omitempty"`
	SMTP        map[string]any    `json:"smtp,omitempty"`
	IMAP        map[string]any    `json:"imap,omitempty"`
	ICMP        *core.ICMPConfig  `json:"icmp,omitempty"`
	GRPC        map[string]any    `json:"grpc,omitempty"`
	WebSocket   map[string]any    `json:"websocket,omitempty"`
	TLS         *core.TLSConfig   `json:"tls,omitempty"`
	Heartbeat   map[string]any    `json:"heartbeat,omitempty"`
	Agent       *core.AgentConfig `json:"agent,omitempty"`
	// Confirmation retries and flap detection (core/flap.go).
	Retries       int                       `json:"retries,omitempty"`
	RetryInterval core.Duration             `json:"retry_interval,omitzero"`
	FlapDetection *core.FlapDetectionConfig `json:"flap_detection,omitempty"`
	CreatedAt     interface{}               `json:"created_at,omitempty"`
	UpdatedAt     interface{}               `json:"updated_at,omitempty"`
	HasSecrets    map[string]bool           `json:"has_secrets,omitempty"`
}

type redactedChannelDTO struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Type         core.AlertChannelType  `json:"type"`
	Enabled      bool                   `json:"enabled"`
	ServerAlerts bool                   `json:"server_alerts,omitempty"`
	WorkspaceID  string                 `json:"workspace_id,omitempty"`
	Config       map[string]any         `json:"config"`
	Filters      []core.AlertFilter     `json:"filters,omitempty"`
	RateLimit    core.RateLimitConfig   `json:"rate_limit"`
	RetryPolicy  core.RetryPolicyConfig `json:"retry_policy"`
	CreatedAt    interface{}            `json:"created_at,omitempty"`
	UpdatedAt    interface{}            `json:"updated_at,omitempty"`
	HasSecrets   map[string]bool        `json:"has_secrets,omitempty"`
	// Delivery is set while notifications wait for this channel.
	Delivery *core.AlertChannelDelivery `json:"delivery,omitempty"`
}

func redactSecretValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	return redactedSecretValue
}

// redactTarget strips URL userinfo while preserving the operational endpoint.
// Userinfo is sent as an Authorization header by net/http, so exposing Target
// verbatim would leak credentials even when protocol-specific fields are safe.
func redactTarget(target string) (string, bool) {
	u, err := url.Parse(target)
	if err != nil {
		// A malformed URL can still contain userinfo-like material. Never reflect
		// it verbatim just because parsing failed.
		if strings.Contains(target, "@") {
			return redactedSecretValue, true
		}
		return target, false
	}
	redacted := *u
	hasSecret := false
	if redacted.User != nil {
		redacted.User = nil
		hasSecret = true
	}
	if sanitized := sanitizeQueryString(redacted.RawQuery); sanitized != redacted.RawQuery {
		redacted.RawQuery = sanitized
		hasSecret = true
	}
	if !hasSecret {
		return target, false
	}
	return redacted.String(), true
}

func isSecretField(name string) bool {
	_, ok := secretFieldNames[strings.ToLower(name)]
	return ok
}

func isSecretContainer(name string) bool {
	_, ok := secretContainerNames[strings.ToLower(name)]
	return ok
}

func cloneMapStringAny(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	maps.Copy(dst, src)
	return dst
}

func cloneMapStringString(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	maps.Copy(dst, src)
	return dst
}

func redactStringMap(src map[string]string) (map[string]any, bool) {
	if src == nil {
		return nil, false
	}
	out := make(map[string]any, len(src))
	hasSecret := false
	for k, v := range src {
		if strings.TrimSpace(v) == "" {
			out[k] = v
			continue
		}
		out[k] = redactedSecretValue
		hasSecret = true
	}
	return out, hasSecret
}

func redactAnyValue(value any, forceSecret bool) (any, bool) {
	switch v := value.(type) {
	case nil:
		return nil, false
	case string:
		if forceSecret {
			return redactSecretValue(v), strings.TrimSpace(v) != ""
		}
		return v, false
	case map[string]string:
		if forceSecret {
			redacted, hasSecret := redactStringMap(v)
			return redacted, hasSecret
		}
		out := make(map[string]any, len(v))
		hasSecret := false
		for key, child := range v {
			secret := forceSecret || isSecretField(key) || isSecretContainer(key)
			redactedChild, childHasSecret := redactAnyValue(child, secret)
			out[key] = redactedChild
			hasSecret = hasSecret || childHasSecret
		}
		return out, hasSecret
	case map[string]any:
		out := make(map[string]any, len(v))
		hasSecret := false
		for key, child := range v {
			secret := forceSecret || isSecretField(key) || isSecretContainer(key)
			redactedChild, childHasSecret := redactAnyValue(child, secret)
			out[key] = redactedChild
			hasSecret = hasSecret || childHasSecret
		}
		return out, hasSecret
	case []string:
		if !forceSecret {
			return slices.Clone(v), false
		}
		out := make([]any, len(v))
		hasSecret := false
		for i, item := range v {
			out[i] = redactSecretValue(item)
			hasSecret = hasSecret || strings.TrimSpace(item) != ""
		}
		return out, hasSecret
	case []any:
		out := make([]any, len(v))
		hasSecret := false
		for i, item := range v {
			redactedChild, childHasSecret := redactAnyValue(item, forceSecret)
			out[i] = redactedChild
			hasSecret = hasSecret || childHasSecret
		}
		return out, hasSecret
	default:
		if forceSecret {
			text := fmt.Sprintf("%v", v)
			if strings.TrimSpace(text) == "" {
				return v, false
			}
			return redactedSecretValue, true
		}
		return v, false
	}
}

func redactTCPConfig(cfg *core.TCPConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"banner_match": cfg.BannerMatch,
		"expect_regex": cfg.ExpectRegex,
	}
	if send, secret := redactAnyValue(cfg.Send, true); send != nil && send != "" {
		out["send"] = send
		return out, secret
	}
	return out, false
}

func redactUDPConfig(cfg *core.UDPConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{"expect_contains": cfg.ExpectContains}
	if send, secret := redactAnyValue(cfg.SendHex, true); send != nil && send != "" {
		out["send_hex"] = send
		return out, secret
	}
	return out, false
}

func redactHTTPConfig(cfg *core.HTTPConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"method":               cfg.Method,
		"valid_status":         slices.Clone(cfg.ValidStatus),
		"body_contains":        cfg.BodyContains,
		"body_regex":           cfg.BodyRegex,
		"json_path":            cloneMapStringString(cfg.JSONPath),
		"json_schema":          cfg.JSONSchema,
		"json_schema_strict":   cfg.JSONSchemaStrict,
		"feather":              cfg.Feather,
		"follow_redirects":     cfg.FollowRedirects,
		"max_redirects":        cfg.MaxRedirects,
		"insecure_skip_verify": cfg.InsecureSkipVerify,
	}
	hasSecret := false
	if responseHeaders, secret := redactAnyValue(cfg.ResponseHeaders, true); responseHeaders != nil {
		out["response_headers"] = responseHeaders
		hasSecret = hasSecret || secret
	}
	if headers, secret := redactAnyValue(cfg.Headers, true); headers != nil {
		out["headers"] = headers
		hasSecret = hasSecret || secret
	}
	if body, secret := redactAnyValue(cfg.Body, true); body != nil && body != "" {
		out["body"] = body
		hasSecret = hasSecret || secret
	}
	return out, hasSecret
}

func redactSMTPConfig(cfg *core.SMTPConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"ehlo_domain":          cfg.EHLODomain,
		"starttls":             cfg.StartTLS,
		"insecure_skip_verify": cfg.InsecureSkipVerify,
		"banner_contains":      cfg.BannerContains,
	}
	hasSecret := false
	if cfg.Auth != nil {
		auth := map[string]any{"username": cfg.Auth.Username}
		if password, secret := redactAnyValue(cfg.Auth.Password, true); password != nil {
			auth["password"] = password
			hasSecret = hasSecret || secret
		}
		out["auth"] = auth
	}
	return out, hasSecret
}

func redactIMAPConfig(cfg *core.IMAPConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"tls":                  cfg.TLS,
		"check_mailbox":        cfg.CheckMailbox,
		"insecure_skip_verify": cfg.InsecureSkipVerify,
	}
	hasSecret := false
	if cfg.Auth != nil {
		auth := map[string]any{"username": cfg.Auth.Username}
		if password, secret := redactAnyValue(cfg.Auth.Password, true); password != nil {
			auth["password"] = password
			hasSecret = hasSecret || secret
		}
		out["auth"] = auth
	}
	return out, hasSecret
}

func redactGRPCConfig(cfg *core.GRPCConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"service":              cfg.Service,
		"tls":                  cfg.TLS,
		"tls_ca":               cfg.TLSCA,
		"insecure_skip_verify": cfg.InsecureSkipVerify,
		"feather":              cfg.Feather,
	}
	metadata, hasSecret := redactAnyValue(cfg.Metadata, true)
	if metadata != nil {
		out["metadata"] = metadata
	}
	return out, hasSecret
}

func redactWebSocketConfig(cfg *core.WebSocketConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{
		"subprotocols":         slices.Clone(cfg.Subprotocols),
		"expect_contains":      cfg.ExpectContains,
		"ping_check":           cfg.PingCheck,
		"feather":              cfg.Feather,
		"insecure_skip_verify": cfg.InsecureSkipVerify,
	}
	headers, hasSecret := redactAnyValue(cfg.Headers, true)
	if headers != nil {
		out["headers"] = headers
	}
	if send, secret := redactAnyValue(cfg.Send, true); send != nil && send != "" {
		out["send"] = send
		hasSecret = hasSecret || secret
	}
	return out, hasSecret
}

// redactHeartbeatConfig hides the ping token; GET /souls/:id/heartbeat
// reveals it to roles that may edit souls.
func redactHeartbeatConfig(cfg *core.HeartbeatConfig) (map[string]any, bool) {
	if cfg == nil {
		return nil, false
	}
	out := map[string]any{"grace": cfg.Grace}
	token, secret := redactAnyValue(cfg.Token, true)
	if secret {
		out["token"] = token
	}
	return out, secret
}

func redactedSoulDTOFromCore(soul *core.Soul) *redactedSoulDTO {
	if soul == nil {
		return nil
	}
	hasSecrets := map[string]bool{}
	setSecretFlag := func(key string, hasSecret bool) {
		if hasSecret {
			hasSecrets[key] = true
		}
	}
	target, targetSecret := redactTarget(soul.Target)
	httpCfg, httpSecret := redactHTTPConfig(soul.HTTP)
	tcpCfg, tcpSecret := redactTCPConfig(soul.TCP)
	udpCfg, udpSecret := redactUDPConfig(soul.UDP)
	smtpCfg, smtpSecret := redactSMTPConfig(soul.SMTP)
	imapCfg, imapSecret := redactIMAPConfig(soul.IMAP)
	grpcCfg, grpcSecret := redactGRPCConfig(soul.GRPC)
	wsCfg, wsSecret := redactWebSocketConfig(soul.WebSocket)
	hbCfg, hbSecret := redactHeartbeatConfig(soul.Heartbeat)
	setSecretFlag("target", targetSecret)
	setSecretFlag("http", httpSecret)
	setSecretFlag("tcp", tcpSecret)
	setSecretFlag("udp", udpSecret)
	setSecretFlag("smtp", smtpSecret)
	setSecretFlag("imap", imapSecret)
	setSecretFlag("grpc", grpcSecret)
	setSecretFlag("websocket", wsSecret)
	setSecretFlag("heartbeat", hbSecret)
	var secretFlags map[string]bool
	if len(hasSecrets) > 0 {
		secretFlags = hasSecrets
	}
	return &redactedSoulDTO{
		ID:            soul.ID,
		WorkspaceID:   soul.WorkspaceID,
		Name:          soul.Name,
		Type:          soul.Type,
		Target:        target,
		Weight:        soul.Weight,
		Timeout:       soul.Timeout,
		Enabled:       soul.Enabled,
		Tags:          slices.Clone(soul.Tags),
		Regions:       slices.Clone(soul.Regions),
		Region:        soul.Region,
		HTTP:          httpCfg,
		TCP:           tcpCfg,
		UDP:           udpCfg,
		DNS:           soul.DNS,
		SMTP:          smtpCfg,
		IMAP:          imapCfg,
		ICMP:          soul.ICMP,
		GRPC:          grpcCfg,
		WebSocket:     wsCfg,
		TLS:           soul.TLS,
		Heartbeat:     hbCfg,
		Agent:         cloneAgentConfig(soul.Agent),
		Retries:       soul.Retries,
		RetryInterval: soul.RetryInterval,
		FlapDetection: cloneFlapDetection(soul.FlapDetection),
		CreatedAt:     soul.CreatedAt,
		UpdatedAt:     soul.UpdatedAt,
		HasSecrets:    secretFlags,
	}
}

func redactedSoulMonitorResponse(soul *core.Soul, status string, lastCheck interface{}, latency int64) soulMonitorDTO {
	return soulMonitorDTO{
		redactedSoulDTO: redactedSoulDTOFromCore(soul),
		Status:          status,
		LastCheck:       lastCheck,
		Latency:         latency,
	}
}

func cloneAgentConfig(a *core.AgentConfig) *core.AgentConfig {
	if a == nil {
		return nil
	}
	c := *a
	return &c
}

func cloneFlapDetection(f *core.FlapDetectionConfig) *core.FlapDetectionConfig {
	if f == nil {
		return nil
	}
	c := *f
	return &c
}

// judgmentFlapping reports the flap flag a judgment carries.
func judgmentFlapping(j *core.Judgment) bool {
	return j != nil && j.Details != nil && j.Details.Flapping
}

// redactedJudgmentFromCore clones a judgment for REST serialization and drops
// raw HTTP response material. Assertions and status metadata are sufficient for
// monitoring, while bodies and headers commonly contain tokens, cookies, PII,
// or provider-specific credentials.
func redactedJudgmentFromCore(judgment *core.Judgment) *core.Judgment {
	if judgment == nil {
		return nil
	}
	out := *judgment
	if judgment.Details != nil {
		details := *judgment.Details
		details.ResponseHeaders = nil
		details.ResponseBody = ""
		details.RedirectChain = slices.Clone(judgment.Details.RedirectChain)
		details.ResolvedAddresses = slices.Clone(judgment.Details.ResolvedAddresses)
		details.Capabilities = slices.Clone(judgment.Details.Capabilities)
		details.Assertions = slices.Clone(judgment.Details.Assertions)
		if judgment.Details.PropagationResult != nil {
			details.PropagationResult = maps.Clone(judgment.Details.PropagationResult)
		}
		out.Details = &details
	}
	return &out
}

func redactChannelConfig(config map[string]interface{}) (map[string]any, bool) {
	if config == nil {
		return map[string]any{}, false
	}
	redacted, hasSecret := redactAnyValue(config, true)
	redactedMap, ok := redacted.(map[string]any)
	if !ok {
		return map[string]any{}, hasSecret
	}
	return redactedMap, hasSecret
}

// visibleChannelFields are the settings an editor needs to see and that hold no
// credential. An ntfy topic is not among them: whoever knows it can read it.
var visibleChannelFields = []string{
	"smtp_host", "smtp_port", "tls", "from", "to", "username", "chat_id", "region", "provider", "server",
}

// channelDTO shows the settings without a credential to those who may change
// the channel. Everyone else gets every value redacted.
func channelDTO(ctx *Context, ch *core.AlertChannel) *redactedChannelDTO {
	dto := redactedChannelDTOFromCore(ch)
	if dto == nil || ctx.User == nil || !core.MemberRole(ctx.User.Role).Can("channels:*") {
		return dto
	}
	for _, key := range visibleChannelFields {
		value, ok := ch.Config[key]
		if !ok {
			continue
		}
		if server, isString := value.(string); isString && key == "server" {
			value, _ = redactTarget(server)
		}
		dto.Config[key] = value
	}
	return dto
}

func redactedChannelDTOFromCore(ch *core.AlertChannel) *redactedChannelDTO {
	if ch == nil {
		return nil
	}
	config, hasSecret := redactChannelConfig(ch.Config)
	var flags map[string]bool
	if hasSecret {
		flags = map[string]bool{"config": true}
	}
	return &redactedChannelDTO{
		ID:           ch.ID,
		Name:         ch.Name,
		Type:         ch.Type,
		Enabled:      ch.Enabled,
		ServerAlerts: ch.ServerAlerts,
		WorkspaceID:  ch.WorkspaceID,
		Config:       config,
		Filters:      slices.Clone(ch.Filters),
		RateLimit:    ch.RateLimit,
		RetryPolicy:  ch.RetryPolicy,
		CreatedAt:    ch.CreatedAt,
		UpdatedAt:    ch.UpdatedAt,
		HasSecrets:   flags,
	}
}

func isRedactedSecretString(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed == "" || trimmed == redactedSecretValue || trimmed == "***"
}

func preserveSecretString(existing, incoming string) string {
	if isRedactedSecretString(incoming) {
		return existing
	}
	return incoming
}

// mergeSecretStringMap puts the stored value back for each redacted one. A
// name that is left out is removed; without a map at all everything is kept.
func mergeSecretStringMap(existing map[string]string, incoming map[string]string) map[string]string {
	if incoming == nil {
		return cloneMapStringString(existing)
	}
	merged := make(map[string]string, len(incoming))
	for key, value := range incoming {
		current := existing[key]
		merged[key] = preserveSecretString(current, value)
	}
	return merged
}

func mergeSecretAnyMap(existing map[string]interface{}, incoming map[string]interface{}) map[string]interface{} {
	if incoming == nil {
		return cloneMapStringAny(existing)
	}
	merged := cloneMapStringAny(existing)
	if merged == nil {
		merged = make(map[string]interface{}, len(incoming))
	}
	for key, value := range incoming {
		current, ok := existing[key]
		switch typed := value.(type) {
		case string:
			// The stored value may be a number: a redacted SMTP port.
			if ok && isRedactedSecretString(typed) {
				continue
			}
			merged[key] = typed
		case []any:
			merged[key] = mergeSecretList(current, typed)
		case map[string]interface{}:
			currentMap, _ := current.(map[string]interface{})
			merged[key] = mergeSecretAnyMap(currentMap, typed)
		case map[string]string:
			currentMap, _ := current.(map[string]string)
			merged[key] = mergeSecretStringMap(currentMap, typed)
		default:
			merged[key] = value
		}
	}
	return merged
}

// mergeSecretList puts the stored entry back for each redacted one. An entry
// without a stored counterpart stays a marker, which redactedConfigKey finds.
func mergeSecretList(existing any, incoming []any) []any {
	var stored []any
	switch typed := existing.(type) {
	case []any:
		stored = typed
	case []string:
		for _, item := range typed {
			stored = append(stored, item)
		}
	}
	merged := slices.Clone(incoming)
	for i, item := range merged {
		if item == redactedSecretValue && i < len(stored) {
			merged[i] = stored[i]
		}
	}
	return merged
}

// redactedConfigKey names a config field that would store the redaction marker
// as its value, or returns "". Such a channel could never deliver.
func redactedConfigKey(config map[string]any) string {
	for _, key := range slices.Sorted(maps.Keys(config)) {
		switch typed := config[key].(type) {
		case string:
			if typed == redactedSecretValue {
				return key
			}
		case []any:
			if slices.Contains(typed, any(redactedSecretValue)) {
				return key
			}
		case map[string]any:
			if redactedConfigKey(typed) != "" {
				return key
			}
		}
	}
	return ""
}

func mergeSoulSecrets(existing, incoming *core.Soul) {
	if existing == nil || incoming == nil {
		return
	}
	// The ping token is server-managed: an update keeps it whatever the
	// body says (the rotate endpoint is the only way to change it).
	if existing.Type == core.CheckHeartbeat && incoming.Type == core.CheckHeartbeat && existing.Heartbeat != nil {
		if incoming.Heartbeat == nil {
			incoming.Heartbeat = &core.HeartbeatConfig{Grace: existing.Heartbeat.Grace}
		}
		incoming.Heartbeat.Token = existing.Heartbeat.Token
	} else if incoming.Heartbeat != nil {
		// Switching to heartbeat: a fresh token is generated.
		incoming.Heartbeat.Token = ""
	}
	// The API shows a target without its login. That target sent back means
	// the stored one, not one without a login.
	if shown, hasLogin := redactTarget(existing.Target); hasLogin && incoming.Target == shown {
		incoming.Target = existing.Target
	}
	// A redaction marker means "reuse the secret already bound to this
	// endpoint", not "copy it to an arbitrary destination". Refuse all
	// implicit reuse when either the protocol or target changes.
	if existing.Type != incoming.Type || existing.Target != incoming.Target {
		return
	}
	if incoming.HTTP != nil && existing.HTTP != nil && strings.EqualFold(existing.HTTP.Method, incoming.HTTP.Method) {
		incoming.HTTP.Headers = mergeSecretStringMap(existing.HTTP.Headers, incoming.HTTP.Headers)
		incoming.HTTP.ResponseHeaders = mergeSecretStringMap(existing.HTTP.ResponseHeaders, incoming.HTTP.ResponseHeaders)
		incoming.HTTP.Body = preserveSecretString(existing.HTTP.Body, incoming.HTTP.Body)
	}
	if incoming.TCP != nil && existing.TCP != nil {
		incoming.TCP.Send = preserveSecretString(existing.TCP.Send, incoming.TCP.Send)
	}
	if incoming.UDP != nil && existing.UDP != nil {
		incoming.UDP.SendHex = preserveSecretString(existing.UDP.SendHex, incoming.UDP.SendHex)
	}
	if incoming.SMTP != nil && existing.SMTP != nil && incoming.SMTP.Auth != nil && existing.SMTP.Auth != nil && incoming.SMTP.Auth.Username == existing.SMTP.Auth.Username {
		incoming.SMTP.Auth.Password = preserveSecretString(existing.SMTP.Auth.Password, incoming.SMTP.Auth.Password)
	}
	if incoming.IMAP != nil && existing.IMAP != nil && incoming.IMAP.Auth != nil && existing.IMAP.Auth != nil && incoming.IMAP.Auth.Username == existing.IMAP.Auth.Username {
		incoming.IMAP.Auth.Password = preserveSecretString(existing.IMAP.Auth.Password, incoming.IMAP.Auth.Password)
	}
	if incoming.GRPC != nil && existing.GRPC != nil {
		incoming.GRPC.Metadata = mergeSecretStringMap(existing.GRPC.Metadata, incoming.GRPC.Metadata)
	}
	if incoming.WebSocket != nil && existing.WebSocket != nil {
		incoming.WebSocket.Headers = mergeSecretStringMap(existing.WebSocket.Headers, incoming.WebSocket.Headers)
		incoming.WebSocket.Send = preserveSecretString(existing.WebSocket.Send, incoming.WebSocket.Send)
	}
}

// redactedSoulKey names a setting that would store the redaction marker as its
// value, or returns "". It would be sent to the monitored server.
func redactedSoulKey(soul *core.Soul) string {
	fields := map[string]string{"target": soul.Target}
	add := func(prefix string, values map[string]string) {
		for name, value := range values {
			fields[prefix+name] = value
		}
	}
	if c := soul.HTTP; c != nil {
		fields["http.body"] = c.Body
		add("http.headers.", c.Headers)
		add("http.response_headers.", c.ResponseHeaders)
	}
	if c := soul.TCP; c != nil {
		fields["tcp.send"] = c.Send
	}
	if c := soul.UDP; c != nil {
		fields["udp.send_hex"] = c.SendHex
	}
	if c := soul.SMTP; c != nil && c.Auth != nil {
		fields["smtp.auth.password"] = c.Auth.Password
	}
	if c := soul.IMAP; c != nil && c.Auth != nil {
		fields["imap.auth.password"] = c.Auth.Password
	}
	if c := soul.GRPC; c != nil {
		add("grpc.metadata.", c.Metadata)
	}
	if c := soul.WebSocket; c != nil {
		fields["websocket.send"] = c.Send
		add("websocket.headers.", c.Headers)
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if fields[key] == redactedSecretValue {
			return key
		}
	}
	return ""
}

// clearableChannelFields are optional settings without a credential: an empty
// value removes them. For any other field it means "keep what is stored".
var clearableChannelFields = []string{"username", "server"}

// clearChannelFields drops the settings the caller emptied from both sides,
// and with a user name its password. It reports whether that changes the
// destination: without a server ntfy.sh is used.
func clearChannelFields(existing, incoming *core.AlertChannel) (movedAway bool) {
	stored, sent := cloneMapStringAny(existing.Config), cloneMapStringAny(incoming.Config)
	for _, key := range clearableChannelFields {
		if value, ok := sent[key].(string); !ok || strings.TrimSpace(value) != "" {
			continue
		}
		old, _ := stored[key].(string)
		movedAway = movedAway || (key == "server" && old != "")
		delete(stored, key)
		delete(sent, key)
		if password, _ := sent["password"].(string); key == "username" && isRedactedSecretString(password) {
			delete(stored, "password")
			delete(sent, "password")
		}
	}
	existing.Config, incoming.Config = stored, sent
	return movedAway
}

func mergeChannelSecrets(stored, incoming *core.AlertChannel) error {
	if stored == nil || incoming == nil || stored.Type != incoming.Type {
		return nil
	}
	existing := &core.AlertChannel{Config: stored.Config}
	movedAway := clearChannelFields(existing, incoming)
	// When the destination endpoint changes, the caller must re-enter secrets
	// explicitly. Preserving a [REDACTED] credential on a different destination
	// would leak the credential to an attacker-controlled endpoint.
	if movedAway || channelDestinationChanged(existing.Config, incoming.Config) {
		if hasRedactedConfigValues(incoming.Config) {
			return fmt.Errorf("channel destination changed: secrets must be re-entered for the new destination")
		}
		return nil
	}
	incoming.Config = mergeSecretAnyMap(existing.Config, incoming.Config)
	return nil
}

// channelDestinationChanged returns true when the channel-type-specific
// destination endpoint has changed between existing and incoming config.
// A redacted placeholder in the incoming config means "preserve the existing
// value", so it is never considered a destination change.
func channelDestinationChanged(existing, incoming map[string]any) bool {
	for _, key := range []string{"url", "webhook_url", "smtp_host", "server"} {
		old, oldOk := existing[key].(string)
		newVal, newOk := incoming[key].(string)
		if oldOk && newOk && old != newVal && !isRedactedSecretString(newVal) {
			return true
		}
	}
	return false
}

// hasRedactedConfigValues returns true when any string value in the config map
// is a redaction placeholder (empty, [REDACTED], or ***), indicating the caller
// expects the existing value to be preserved.
func hasRedactedConfigValues(config map[string]any) bool {
	for _, v := range config {
		if s, ok := v.(string); ok && isRedactedSecretString(s) {
			return true
		}
		if m, ok := v.(map[string]any); ok {
			for _, mv := range m {
				if s, ok := mv.(string); ok && isRedactedSecretString(s) {
					return true
				}
			}
		}
	}
	return false
}

func mcpTextResult(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(data)
}
