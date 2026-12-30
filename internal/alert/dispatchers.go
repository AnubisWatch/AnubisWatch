package alert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/mail"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
)

// sharedHTTPClient is a concurrency-safe, lazily-initialized HTTP client
// used by all dispatchers. This eliminates the race condition in the
// previous per-dispatcher nil-check-then-initialize pattern.
var sharedHTTPClient struct {
	once sync.Once
	c    *http.Client
}

// alertProxy is the explicit alerting.proxy URL, or nil. It is read when the
// shared client is built, so ConfigureHTTPProxy must run before the first send.
var alertProxy *url.URL

// ConfigureHTTPProxy sets alerting.proxy for HTTP alert channels; "" means
// direct connections through the SSRF-checked dialer. Call it at startup,
// before any alert is sent.
func ConfigureHTTPProxy(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		alertProxy = nil
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("alerting.proxy must be an http:// or https:// URL")
	}
	alertProxy = u
	return nil
}

func getHTTPClient() *http.Client {
	sharedHTTPClient.once.Do(func() {
		transport := newDispatcherTransport()
		if alertProxy != nil {
			transport = newProxiedDispatcherTransport(alertProxy)
		}
		sharedHTTPClient.c = &http.Client{
			Timeout:   30 * time.Second,
			Transport: transport,
			// Disable redirects to prevent SSRF via HTTP redirects
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	})
	return sharedHTTPClient.c
}

// newDispatcherTransport builds the transport every HTTP alert channel uses.
// Dispatchers validate a channel URL when it is saved and again before a
// send, but that resolution and the connection's own resolution were two
// separate DNS lookups: a hostname that answered with a public address for
// the check and a private one for the dial (DNS rebinding) reached internal
// services. Dialing through probe.SafeDialContext validates the addresses
// the connection actually uses and pins it to one of them, under the same
// security.allow_private_targets / allowed_networks policy as probes.
//
// Proxy is deliberately nil, matching the probe HTTP checker: with an
// environment proxy the dial goes to the proxy, which resolves and connects
// to the alert target itself, bypassing the policy entirely.
func newDispatcherTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: probe.SafeDialContext(&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}),
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// newProxiedDispatcherTransport sends every HTTP alert through the operator's
// explicit alerting.proxy. The proxy is usually on a private network, so the
// connection to it is a plain dial outside the SSRF policy; dispatchers still
// run probe.ValidateTarget on the target before each send, but the proxy
// resolves the name itself, so DNS-rebinding protection is the proxy's job.
func newProxiedDispatcherTransport(proxy *url.URL) *http.Transport {
	t := newDispatcherTransport()
	t.Proxy = http.ProxyURL(proxy)
	t.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return t
}

// redactURL renders a request URL without the parts that can carry a credential:
// a Slack/Discord webhook URL is the secret itself, and a Telegram bot token lives
// in the path. The scheme and host are kept so a failure stays diagnosable.
func redactURL(u *url.URL) string {
	if u == nil || u.Host == "" {
		return "<redacted-url>"
	}
	return u.Scheme + "://" + u.Host + "/<redacted>"
}

// redactedRequestError renders a transport failure without leaking the request URL.
// Go's url.Error prints the full URL, and the alert manager logs the error it gets
// back ("Failed to send alert"), so a credential embedded in the URL would land in
// the log stream.
func redactedRequestError(err error, req *http.Request) error {
	if req == nil || req.URL == nil {
		return fmt.Errorf("request failed: %w", err)
	}
	redacted := redactURL(req.URL)
	return &requestError{
		text: fmt.Sprintf("failed to send request to %s: %s", redacted,
			strings.ReplaceAll(err.Error(), req.URL.String(), redacted)),
		reason: deliveryFailureReason(err),
	}
}

// closeResponseBody drains and closes the response body to ensure connection reuse
// and prevent resource leaks. This helper should be used instead of defer resp.Body.Close()
func closeResponseBody(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		// Best-effort drain so the connection can be reused; the body is
		// closed regardless and a partial drain is not actionable.
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// SlackDispatcher sends alerts to Slack via webhooks
type SlackDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to Slack
func (d *SlackDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	webhookURL, _ := channel.Config["webhook_url"].(string)
	if webhookURL == "" {
		return fmt.Errorf("missing webhook_url")
	}

	// Build Slack message
	color := d.getColor(event.Severity, event.Status)
	if event.Breach && color == "good" {
		color = "warning"
	}
	emoji := eventEmoji(event, d.getEmoji)
	name := slackEscaper.Replace(event.SoulName)
	title := fmt.Sprintf("%s %s: %s", emoji, eventLabel(event), name)

	fields := []slackField{
		{Title: subjectLabel(event), Value: name, Short: true},
		{Title: "Status", Value: eventLabel(event), Short: true},
		{Title: "Time", Value: event.Timestamp.Format(time.RFC3339), Short: true},
	}

	for key, value := range event.Details {
		fields = append(fields, slackField{
			Title: key,
			Value: slackEscaper.Replace(value),
			Short: true,
		})
	}

	attachment := slackAttachment{
		Color:     color,
		Title:     title,
		Text:      slackEscaper.Replace(event.Message),
		Fields:    fields,
		Timestamp: event.Timestamp.Unix(),
		Footer:    "AnubisWatch",
	}

	payload := slackPayload{
		Text:        fmt.Sprintf("%s: %s", name, eventLabel(event)),
		Attachments: []slackAttachment{attachment},
	}
	if event.Severity == core.SeverityCritical && !event.IsRecovery() {
		if mentions := slackMentions(channel.Config); mentions != "" {
			payload.Text = mentions + " " + payload.Text
			payload.LinkNames = 1
		}
	}
	payload.Channel, _ = channel.Config["channel"].(string)

	if username, ok := channel.Config["username"].(string); ok {
		payload.Username = username
	}
	if icon, ok := channel.Config["icon_emoji"].(string); ok {
		payload.IconEmoji = icon
	}

	data, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, "POST", webhookURL, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates Slack configuration
func (d *SlackDispatcher) Validate(config map[string]any) error {
	webhookURL, ok := config["webhook_url"]
	if !ok {
		return fmt.Errorf("webhook_url is required")
	}
	if s, ok := webhookURL.(string); ok {
		if err := probe.ValidateTarget(s); err != nil {
			return fmt.Errorf("webhook_url SSRF validation failed: %w", err)
		}
	}
	return nil
}

func (d *SlackDispatcher) getColor(severity core.Severity, status core.SoulStatus) string {
	if status == core.SoulAlive {
		return "good"
	}
	switch severity {
	case core.SeverityCritical:
		return "danger"
	case core.SeverityWarning:
		return "warning"
	default:
		return "#439FE0"
	}
}

func (d *SlackDispatcher) getEmoji(status core.SoulStatus) string {
	switch status {
	case core.SoulAlive:
		return "✅"
	case core.SoulDead:
		return "🔴"
	case core.SoulDegraded:
		return "⚠️"
	default:
		return "ℹ️"
	}
}

// Slack types

type slackPayload struct {
	Text        string            `json:"text"`
	Channel     string            `json:"channel,omitempty"`
	LinkNames   int               `json:"link_names,omitempty"`
	Username    string            `json:"username,omitempty"`
	IconEmoji   string            `json:"icon_emoji,omitempty"`
	Attachments []slackAttachment `json:"attachments"`
}

type slackAttachment struct {
	Color     string       `json:"color"`
	Title     string       `json:"title"`
	Text      string       `json:"text"`
	Fields    []slackField `json:"fields"`
	Timestamp int64        `json:"ts"`
	Footer    string       `json:"footer"`
}

type slackField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

// DiscordDispatcher sends alerts to Discord via webhooks
type DiscordDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to Discord
func (d *DiscordDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	webhookURL, _ := channel.Config["webhook_url"].(string)
	if webhookURL == "" {
		return fmt.Errorf("missing webhook_url")
	}

	// Build Discord embed
	color := d.getColor(event.Severity, event.Status)
	if event.Breach && color == 0x00FF00 {
		color = 0xFFA500
	}
	// Discord refuses the whole message over an empty field or a long text.
	name := orDash(truncate(event.SoulName, 200))
	title := fmt.Sprintf("%s: %s", name, eventLabel(event))

	fields := []discordField{
		{Name: subjectLabel(event), Value: name, Inline: true},
		{Name: "Status", Value: eventLabel(event), Inline: true},
	}

	for key, value := range event.Details {
		fields = append(fields, discordField{
			Name:   orDash(truncate(key, 256)),
			Value:  orDash(truncate(value, 500)),
			Inline: true,
		})
	}

	embed := discordEmbed{
		Title:       title,
		Description: truncate(event.Message, 3000),
		Color:       color,
		Fields:      fields,
		Timestamp:   event.Timestamp.Format(time.RFC3339),
		Footer: &discordFooter{
			Text: "AnubisWatch",
		},
	}

	payload := discordPayload{
		Content: fmt.Sprintf("%s: **%s**", name, eventLabel(event)),
		Embeds:  []discordEmbed{embed},
	}

	if username, ok := channel.Config["username"].(string); ok {
		payload.Username = username
	}
	if avatar, ok := channel.Config["avatar_url"].(string); ok {
		payload.AvatarURL = avatar
	}

	data, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, "POST", webhookURL, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates Discord configuration
func (d *DiscordDispatcher) Validate(config map[string]any) error {
	webhookURL, ok := config["webhook_url"]
	if !ok {
		return fmt.Errorf("webhook_url is required")
	}
	if s, ok := webhookURL.(string); ok {
		if err := probe.ValidateTarget(s); err != nil {
			return fmt.Errorf("webhook_url SSRF validation failed: %w", err)
		}
	}
	return nil
}

func (d *DiscordDispatcher) getColor(severity core.Severity, status core.SoulStatus) int {
	if status == core.SoulAlive {
		return 0x00FF00 // Green
	}
	switch severity {
	case core.SeverityCritical:
		return 0xFF0000 // Red
	case core.SeverityWarning:
		return 0xFFA500 // Orange
	default:
		return 0x439FE0 // Blue
	}
}

// Discord types

type discordPayload struct {
	Content   string         `json:"content"`
	Username  string         `json:"username,omitempty"`
	AvatarURL string         `json:"avatar_url,omitempty"`
	Embeds    []discordEmbed `json:"embeds"`
}

type discordEmbed struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Color       int            `json:"color"`
	Fields      []discordField `json:"fields"`
	Timestamp   string         `json:"timestamp"`
	Footer      *discordFooter `json:"footer,omitempty"`
}

type discordField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

type discordFooter struct {
	Text string `json:"text"`
}

// statusLabel names a status for the person who reads the alert.
func subjectLabel(event *core.AlertEvent) string {
	if event.Kind == core.AlertKindServer {
		return "Server"
	}
	return "Monitor"
}

func statusLabel(status core.SoulStatus) string {
	switch status {
	case core.SoulAlive:
		return "Up"
	case core.SoulDead:
		return "Down"
	case core.SoulDegraded:
		return "Degraded"
	case core.SoulEmbalmed:
		return "Maintenance"
	default:
		return "Unknown"
	}
}

// EmailDispatcher sends alerts via SMTP
type EmailDispatcher struct {
	logger *slog.Logger
}

// Send sends an email alert.
//
// Channel config: smtp_host, smtp_port (default 587), from, to (list),
// optional username/password, and tls: "auto" (default; implicit TLS on port
// 465, otherwise STARTTLS when offered), "implicit", "starttls" (required),
// or "none".
func (d *EmailDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	smtpHost, _ := channel.Config["smtp_host"].(string)
	smtpPort := 587
	switch port := channel.Config["smtp_port"].(type) {
	case float64:
		smtpPort = int(port)
	case int:
		smtpPort = port
	case string:
		if n, err := strconv.Atoi(port); err == nil {
			smtpPort = n
		}
	}
	username, _ := channel.Config["username"].(string)
	password, _ := channel.Config["password"].(string)
	from, _ := channel.Config["from"].(string)
	tlsMode, _ := channel.Config["tls"].(string)

	recipients := recipients(channel.Config)
	if len(recipients) == 0 {
		return fmt.Errorf("no recipients configured")
	}
	if from == "" {
		from = "anubis@" + smtpHost
	}
	for _, addr := range append([]string{from}, recipients...) {
		if strings.ContainsAny(addr, "\r\n") {
			return fmt.Errorf("invalid email address %q", addr)
		}
	}

	subject := fmt.Sprintf("[%s] %s - %s", eventLabel(event), event.SoulName, event.Severity)
	if template, _ := channel.Config["subject_template"].(string); strings.TrimSpace(template) != "" {
		subject = renderTemplate(template, event, eventState(event), nil)
	}
	msg := buildEmailMessage(from, recipients, subject, d.buildEmailBody(event), time.Now())

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if err := sendSMTP(ctx, smtpHost, smtpPort, tlsMode, username, password, from, recipients, msg); err != nil {
		var partial *mail.PartialError
		if errors.As(err, &partial) {
			d.logger.Warn("Some recipients of an alert email were refused", "channel", channel.ID, "delivered", partial.Accepted, "error", partial.Err)
			return nil
		}
		return fmt.Errorf("failed to send email: %w", err)
	}
	return nil
}

// buildEmailMessage renders an RFC 5322 message. Header values are
// RFC 2047-encoded, which also neutralises CR/LF in soul names.
func buildEmailMessage(from string, to []string, subject, htmlBody string, now time.Time) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + now.UTC().Format(time.RFC1123Z) + "\r\n")
	domain := "anubis.local"
	if at := strings.LastIndex(from, "@"); at >= 0 && at < len(from)-1 {
		domain = strings.Trim(from[at+1:], "<> ")
	}
	b.WriteString("Message-ID: <" + core.GenerateID() + "@" + domain + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(htmlBody, "\r\n", "\n"), "\n", "\r\n"))
	return []byte(b.String())
}

// sendSMTP delivers msg honouring ctx for dial and I/O. The transport (SSRF-safe
// dial, TLS modes, guarded AUTH PLAIN) is shared with the server-level relay
// in internal/mail.
func sendSMTP(ctx context.Context, host string, port int, tlsMode, username, password, from string, to []string, msg []byte) error {
	return mail.SendRaw(ctx, mail.Server{Host: host, Port: port, TLS: tlsMode, Username: username, Password: password}, from, to, msg)
}

// Validate validates email configuration
//
// A literal smtp_host IP is checked against the SSRF policy here so a blocked
// address is rejected when the channel is saved. A host name is not resolved
// here (saving a channel must not depend on DNS); it is enforced when the
// send dials it.
func (d *EmailDispatcher) Validate(config map[string]any) error {
	host, _ := config["smtp_host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("smtp_host is required")
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if err := probe.ValidateAddress(ip.String()); err != nil {
			return fmt.Errorf("smtp_host blocked: %w", err)
		}
	}
	if _, ok := config["to"]; !ok {
		return fmt.Errorf("to is required")
	}
	return nil
}

func (d *EmailDispatcher) buildEmailBody(event *core.AlertEvent) string {
	var statusColor string
	switch status := event.Status; {
	case event.Breach:
		statusColor = "#ffc107"
	case status == core.SoulAlive:
		statusColor = "#28a745"
	case status == core.SoulDead:
		statusColor = "#dc3545"
	case status == core.SoulDegraded:
		statusColor = "#ffc107"
	default:
		statusColor = "#6c757d"
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<!DOCTYPE html>
<html>
<head><title>AnubisWatch Alert</title></head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
<h2 style="color: %s;">%s</h2>
<p><strong>%s:</strong> %s</p>
<p><strong>Status:</strong> %s</p>
<p><strong>Time:</strong> %s</p>
<p><strong>Message:</strong> %s</p>
<h3>Details:</h3>
<ul>`, statusColor, eventLabel(event), subjectLabel(event), html.EscapeString(event.SoulName), eventLabel(event), event.Timestamp.UTC().Format("2006-01-02 15:04:05 UTC"), html.EscapeString(event.Message))

	for _, key := range slices.Sorted(maps.Keys(event.Details)) {
		value := event.Details[key]
		b.WriteString("<li><strong>")
		b.WriteString(html.EscapeString(key))
		b.WriteString(":</strong> ")
		b.WriteString(html.EscapeString(value))
		b.WriteString("</li>")
	}

	b.WriteString(`</ul>
<hr>
<p style="font-size: 12px; color: #666;">This alert was sent by AnubisWatch - The Judgment Never Sleeps</p>
</body>
</html>`)

	return b.String()
}

// PagerDutyDispatcher sends alerts to PagerDuty
type PagerDutyDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to PagerDuty
func (d *PagerDutyDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	integrationKey, _ := channel.Config["integration_key"].(string)
	if integrationKey == "" {
		return fmt.Errorf("missing integration_key")
	}

	// Build PagerDuty event
	severity := d.mapSeverity(event.Severity)
	switch custom := strings.ToLower(mapped(channel.Config, "severity_map", event.Severity)); custom {
	case "critical", "error", "warning", "info": // all that PagerDuty knows
		severity = custom
	}
	action := "trigger"
	if event.IsRecovery() {
		action = "resolve"
	}

	payload := pagerDutyPayload{
		RoutingKey:  integrationKey,
		EventAction: action,
		DedupKey:    fmt.Sprintf("anubis-%s", event.SoulID),
		Payload: pagerDutyEventPayload{
			Summary:   truncate(fmt.Sprintf("%s: %s", event.SoulName, event.Message), 1024),
			Severity:  severity,
			Source:    "anubiswatch",
			Component: event.SoulName,
			Group:     string(event.Status),
			Class:     string(event.ChannelType),
			CustomDetails: map[string]any{
				"soul_id":     event.SoulID,
				"status":      event.Status,
				"prev_status": event.PrevStatus,
				"message":     event.Message,
			},
		},
	}

	data, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, "POST", "https://events.pagerduty.com/v2/enqueue", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates PagerDuty configuration
func (d *PagerDutyDispatcher) Validate(config map[string]any) error {
	if _, ok := config["integration_key"]; !ok {
		return fmt.Errorf("integration_key is required")
	}
	return nil
}

func (d *PagerDutyDispatcher) mapSeverity(severity core.Severity) string {
	switch severity {
	case core.SeverityCritical:
		return "critical"
	case core.SeverityWarning:
		return "warning"
	case core.SeverityInfo:
		return "info"
	default:
		return "error"
	}
}

// PagerDuty types
type pagerDutyPayload struct {
	RoutingKey  string                `json:"routing_key"`
	EventAction string                `json:"event_action"`
	DedupKey    string                `json:"dedup_key"`
	Payload     pagerDutyEventPayload `json:"payload"`
}

type pagerDutyEventPayload struct {
	Summary       string         `json:"summary"`
	Severity      string         `json:"severity"`
	Source        string         `json:"source"`
	Component     string         `json:"component"`
	Group         string         `json:"group"`
	Class         string         `json:"class"`
	CustomDetails map[string]any `json:"custom_details"`
}

// OpsGenieDispatcher sends alerts to OpsGenie
type OpsGenieDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to OpsGenie
func (d *OpsGenieDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	apiKey, _ := channel.Config["api_key"].(string)
	if apiKey == "" {
		return fmt.Errorf("missing api_key")
	}

	region := "us"
	if r, ok := channel.Config["region"].(string); ok && r != "" {
		region = r
	}

	host := "api.opsgenie.com"
	if region == "eu" {
		host = "api.eu.opsgenie.com"
	}

	// Build alert
	priority := "P3"
	switch event.Severity {
	case core.SeverityCritical:
		priority = "P1"
	case core.SeverityWarning:
		priority = "P2"
	}
	switch custom := strings.ToUpper(mapped(channel.Config, "priority_map", event.Severity)); custom {
	case "P1", "P2", "P3", "P4", "P5":
		priority = custom
	}

	payload := opsGeniePayload{
		Message:     truncate(fmt.Sprintf("%s: %s", event.SoulName, event.Message), 130),
		Description: truncate(event.Message, 15000),
		Priority:    priority,
		Alias:       fmt.Sprintf("anubis-%s", event.SoulID),
		Details:     event.Details,
		Entity:      truncate(event.SoulName, 512),
		Tags:        []string{eventState(event), string(event.Severity)},
	}

	if event.IsRecovery() {
		return d.closeAlert(ctx, host, apiKey, payload.Alias)
	}

	data, _ := json.Marshal(payload)

	url := fmt.Sprintf("https://%s/v2/alerts", host)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "GenieKey "+apiKey)

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	// Opsgenie works through alerts later and answers 202 Accepted.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

func (d *OpsGenieDispatcher) closeAlert(ctx context.Context, host, apiKey, alias string) error {
	url := fmt.Sprintf("https://%s/v2/alerts/%s/close?identifierType=alias", host, alias)
	req, err := http.NewRequestWithContext(ctx, "POST", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "GenieKey "+apiKey)

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer closeResponseBody(resp)

	if resp.StatusCode >= 400 {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates OpsGenie configuration
func (d *OpsGenieDispatcher) Validate(config map[string]any) error {
	if _, ok := config["api_key"]; !ok {
		return fmt.Errorf("api_key is required")
	}
	return nil
}

// OpsGenie types
type opsGeniePayload struct {
	Message     string            `json:"message"`
	Description string            `json:"description"`
	Priority    string            `json:"priority"`
	Alias       string            `json:"alias"`
	Details     map[string]string `json:"details"`
	Entity      string            `json:"entity"`
	Tags        []string          `json:"tags"`
}

// NtfyDispatcher sends alerts to Ntfy
type NtfyDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to Ntfy
func (d *NtfyDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	server, _ := channel.Config["server"].(string)
	if server == "" {
		server = "https://ntfy.sh"
	}
	topic, _ := channel.Config["topic"].(string)
	if topic == "" {
		return fmt.Errorf("missing topic")
	}

	priority := "default"
	switch event.Severity {
	case core.SeverityCritical:
		priority = "urgent"
	case core.SeverityWarning:
		priority = "high"
	}
	if custom := mapped(channel.Config, "priority_map", event.Severity); custom != "" {
		priority = custom
	}

	message := fmt.Sprintf("%s: %s", event.SoulName, event.Message)
	url := fmt.Sprintf("%s/%s", server, topic)

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader([]byte(message)))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Title", fmt.Sprintf("AnubisWatch - %s", eventState(event)))
	req.Header.Set("Priority", priority)
	req.Header.Set("Tags", fmt.Sprintf("anubiswatch,%s", eventState(event)))

	if clickURL, ok := channel.Config["click_url"].(string); ok {
		req.Header.Set("Click", clickURL)
	}
	if iconURL, ok := channel.Config["icon_url"].(string); ok {
		req.Header.Set("Icon", iconURL)
	}

	if token, ok := channel.Config["token"].(string); ok && token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates Ntfy configuration
func (d *NtfyDispatcher) Validate(config map[string]any) error {
	server, ok := config["server"]
	if ok {
		if s, ok := server.(string); ok && s != "" {
			if err := probe.ValidateTarget(s); err != nil {
				return fmt.Errorf("server SSRF validation failed: %w", err)
			}
		}
	}
	if _, ok := config["topic"]; !ok {
		return fmt.Errorf("topic is required")
	}
	return nil
}

// TelegramDispatcher sends alerts to Telegram
type TelegramDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to Telegram
func (d *TelegramDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	botToken, _ := channel.Config["bot_token"].(string)
	if botToken == "" {
		return fmt.Errorf("missing bot_token")
	}
	chatID, _ := channel.Config["chat_id"].(string)
	if chatID == "" {
		return fmt.Errorf("missing chat_id")
	}

	// Build message
	emoji := eventEmoji(event, d.getEmoji)
	message := fmt.Sprintf("%s *%s*\n\n*%s:* %s\n*Status:* %s\n*Severity:* %s\n*Time:* %s\n\n*Message:*\n%s",
		emoji,
		eventLabel(event),
		subjectLabel(event),
		escapeTelegramMarkdown(truncate(event.SoulName, 200)),
		eventLabel(event),
		event.Severity,
		event.Timestamp.Format(time.RFC3339),
		escapeTelegramMarkdown(truncate(event.Message, 2500))) // a message may have 4096 characters

	// Add details
	if len(event.Details) > 0 {
		var detailsBuilder strings.Builder
		detailsBuilder.WriteString("\n\n*Details:*\n")
		for key, value := range event.Details {
			fmt.Fprintf(&detailsBuilder, "• *%s:* %s\n", escapeTelegramMarkdown(key), escapeTelegramMarkdown(truncate(value, 150)))
		}
		message += detailsBuilder.String()
	}

	message += "\n_AnubisWatch — The Judgment Never Sleeps_"

	// Build request
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	payload := map[string]string{
		"chat_id":    chatID,
		"text":       message,
		"parse_mode": "Markdown",
	}

	// Disable notifications for non-critical alerts
	if event.Severity != core.SeverityCritical {
		payload["disable_notification"] = "true"
	}

	data, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// telegramMarkdownEscaper backslash-escapes the entity characters of Telegram's
// legacy Markdown parse mode.
var telegramMarkdownEscaper = strings.NewReplacer("\\", "\\\\", "_", "\\_", "*", "\\*", "`", "\\`", "[", "\\[")

// escapeTelegramMarkdown makes user-controlled text literal under
// parse_mode=Markdown. An unbalanced entity character (a soul named
// "billing_api") otherwise makes Telegram reject the whole message.
func escapeTelegramMarkdown(s string) string {
	return telegramMarkdownEscaper.Replace(s)
}

// Validate validates Telegram configuration
func (d *TelegramDispatcher) Validate(config map[string]any) error {
	if _, ok := config["bot_token"]; !ok {
		return fmt.Errorf("bot_token is required")
	}
	if _, ok := config["chat_id"]; !ok {
		return fmt.Errorf("chat_id is required")
	}
	return nil
}

func (d *TelegramDispatcher) getEmoji(status core.SoulStatus) string {
	switch status {
	case core.SoulAlive:
		return "✅"
	case core.SoulDead:
		return "🔴"
	case core.SoulDegraded:
		return "⚠️"
	default:
		return "ℹ️"
	}
}

// SMSDispatcher sends alerts via SMS (Twilio/Vonage)
type SMSDispatcher struct {
	logger *slog.Logger
}

// Send sends an SMS alert
func (d *SMSDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	provider, _ := channel.Config["provider"].(string)
	if provider == "" {
		provider = "twilio"
	}

	switch provider {
	case "twilio":
		return d.sendTwilio(ctx, event, channel)
	case "vonage":
		return d.sendVonage(ctx, event, channel)
	default:
		return d.sendTwilio(ctx, event, channel)
	}
}

func (d *SMSDispatcher) sendTwilio(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	accountSID, _ := channel.Config["account_sid"].(string)
	authToken, _ := channel.Config["auth_token"].(string)
	from, _ := channel.Config["from"].(string)

	if accountSID == "" || authToken == "" || from == "" {
		return fmt.Errorf("missing twilio credentials")
	}

	toList := recipients(channel.Config)
	if len(toList) == 0 {
		return fmt.Errorf("no recipients configured")
	}

	template, _ := channel.Config["template"].(string)
	if template == "" {
		template = "AnubisWatch: {{.SoulName}} is {{.Status}} - {{.Message}}"
	}

	message := truncate(renderTemplate(template, event, eventState(event), nil), maxSMSLength)

	twilioURL := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", accountSID)

	// One request sends one message to one number.
	return d.sendToEach(channel, toList, func(to string) error {
		data := url.Values{"From": {from}, "Body": {message}, "To": {to}}
		return d.postTwilio(ctx, twilioURL, accountSID, authToken, data)
	})
}

// maxSMSLength is the longest text Twilio takes; it splits it into parts.
const maxSMSLength = 1600

// sendToEach sends to one number after the other. A number that is refused
// must not keep the alert from the others, nor make them get it again with
// every retry: only if nobody was reached has the send failed.
func (d *SMSDispatcher) sendToEach(channel *core.AlertChannel, numbers []string, send func(to string) error) error {
	reached := 0
	var failure error
	for _, to := range numbers {
		if err := send(to); err != nil {
			failure = err
			continue
		}
		reached++
	}
	if reached == 0 {
		return failure
	}
	if failure != nil {
		d.logger.Warn("Some recipients of an alert SMS were not reached", "channel", channel.ID, "reached", reached, "recipients", len(numbers), "error", failure)
	}
	return nil
}

func (d *SMSDispatcher) postTwilio(ctx context.Context, twilioURL, accountSID, authToken string, data url.Values) error {
	req, err := http.NewRequestWithContext(ctx, "POST", twilioURL, strings.NewReader(data.Encode()))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.SetBasicAuth(accountSID, authToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

func (d *SMSDispatcher) sendVonage(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	apiKey, _ := channel.Config["api_key"].(string)
	apiSecret, _ := channel.Config["api_secret"].(string)
	from, _ := channel.Config["from"].(string)

	if apiKey == "" || apiSecret == "" || from == "" {
		return fmt.Errorf("missing vonage credentials")
	}

	toList := recipients(channel.Config)
	if len(toList) == 0 {
		return fmt.Errorf("no recipients configured")
	}

	template, _ := channel.Config["template"].(string)
	if template == "" {
		template = "AnubisWatch: {{.SoulName}} is {{.Status}} - {{.Message}}"
	}

	message := truncate(renderTemplate(template, event, eventState(event), nil), maxSMSLength)

	return d.sendToEach(channel, toList, func(to string) error {
		payload := map[string]string{
			"api_key":    apiKey,
			"api_secret": apiSecret,
			"from":       from,
			"to":         to,
			"text":       message,
		}
		// Without it, characters outside the GSM alphabet such as ş, ğ and ı
		// arrive as question marks.
		if strings.ContainsFunc(message, func(r rune) bool { return r > 127 }) {
			payload["type"] = "unicode"
		}
		return postVonage(ctx, payload)
	})
}

func postVonage(ctx context.Context, payload map[string]string) error {
	data, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://rest.nexmo.com/sms/json", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := getHTTPClient().Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}
	// A refused message is reported in the body of a 200.
	var answer struct {
		Messages []struct {
			Status string `json:"status"`
			Error  string `json:"error-text"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil {
		return fmt.Errorf("vonage: unreadable answer: %w", err)
	}
	for _, message := range answer.Messages {
		if message.Status != "0" {
			return fmt.Errorf("vonage refused the message: status %s: %s", message.Status, message.Error)
		}
	}
	return nil
}

// Validate validates SMS configuration
func (d *SMSDispatcher) Validate(config map[string]any) error {
	provider, _ := config["provider"].(string)
	if provider == "" {
		provider = "twilio"
	}

	switch provider {
	case "twilio":
		if _, ok := config["account_sid"]; !ok {
			return fmt.Errorf("account_sid is required for twilio")
		}
		if _, ok := config["auth_token"]; !ok {
			return fmt.Errorf("auth_token is required for twilio")
		}
	case "vonage":
		if _, ok := config["api_key"]; !ok {
			return fmt.Errorf("api_key is required for vonage")
		}
		if _, ok := config["api_secret"]; !ok {
			return fmt.Errorf("api_secret is required for vonage")
		}
	}

	if _, ok := config["to"]; !ok {
		return fmt.Errorf("to is required")
	}

	return nil
}

// WebHookDispatcher sends alerts to generic webhooks
type WebHookDispatcher struct {
	logger *slog.Logger
}

// Send sends an alert to a webhook
func (d *WebHookDispatcher) Send(ctx context.Context, event *core.AlertEvent, channel *core.AlertChannel) error {
	webhookURL, _ := channel.Config["url"].(string)
	if webhookURL == "" {
		return fmt.Errorf("missing url")
	}

	// SSRF protection - validate webhook URL
	if err := probe.ValidateTarget(webhookURL); err != nil {
		return fmt.Errorf("SSRF validation failed: %w", err)
	}

	method := "POST"
	if m, ok := channel.Config["method"].(string); ok && m != "" {
		method = m
	}

	// Build payload
	payload := map[string]any{
		"id":          event.ID,
		"soul_id":     event.SoulID,
		"soul_name":   event.SoulName,
		"status":      event.Status,
		"prev_status": event.PrevStatus,
		"severity":    event.Severity,
		"message":     event.Message,
		"details":     event.Details,
		"timestamp":   event.Timestamp,
		// status alone does not tell a slow monitor that is up from one that
		// is back.
		"firing": !event.IsRecovery(),
	}

	data, _ := json.Marshal(payload)

	// Apply template if provided
	template, _ := channel.Config["template"].(string)
	if template == "" {
		template, _ = channel.Config["body_template"].(string)
	}
	if template != "" {
		data = []byte(renderBody(template, event))
	}

	req, err := http.NewRequestWithContext(ctx, method, webhookURL, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "AnubisWatch/1.0")

	// Add custom headers
	if headers, ok := channel.Config["headers"].(map[string]any); ok {
		for k, v := range headers {
			if val, ok := v.(string); ok {
				req.Header.Set(k, val)
			}
		}
	}

	// Add HMAC signature if secret is configured
	if secret, ok := channel.Config["secret"].(string); ok && secret != "" {
		sig := hmacSha256(data, secret)
		req.Header.Set("X-Anubis-Signature", sig)
	}

	client := getHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return redactedRequestError(err, req)
	}
	defer closeResponseBody(resp)

	// A redirect is not followed: the alert has not arrived anywhere.
	if resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	return nil
}

// Validate validates webhook configuration
func (d *WebHookDispatcher) Validate(config map[string]any) error {
	url, ok := config["url"]
	if !ok {
		return fmt.Errorf("url is required")
	}

	webhookURL, ok := url.(string)
	if !ok || webhookURL == "" {
		return fmt.Errorf("url must be a non-empty string")
	}

	// SSRF protection - validate webhook URL at configuration time
	if err := probe.ValidateTarget(webhookURL); err != nil {
		return fmt.Errorf("SSRF validation failed: %w", err)
	}

	return nil
}

func hmacSha256(data []byte, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
