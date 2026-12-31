package core

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Verdict is the alert decision — the judgment pronounced upon a soul.
type Verdict struct {
	ID             string        `json:"id"`
	WorkspaceID    string        `json:"workspace_id"`
	SoulID         string        `json:"soul_id"`
	RuleID         string        `json:"rule_id"`
	Severity       Severity      `json:"severity"`
	Status         VerdictStatus `json:"status"`
	Message        string        `json:"message"`
	FiredAt        time.Time     `json:"fired_at"`
	AcknowledgedAt *time.Time    `json:"acknowledged_at,omitempty"`
	AcknowledgedBy string        `json:"acknowledged_by,omitempty"`
	ResolvedAt     *time.Time    `json:"resolved_at,omitempty"`
	Judgments      []string      `json:"judgments"` // judgment IDs that caused this
}

// Severity represents alert severity levels
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
)

// VerdictStatus represents the current state of a verdict
type VerdictStatus string

const (
	VerdictActive       VerdictStatus = "active"
	VerdictAcknowledged VerdictStatus = "acknowledged"
	VerdictResolved     VerdictStatus = "resolved"
)

// AlertRule defines when and how to fire a verdict
type AlertRule struct {
	ID          string            `json:"id" yaml:"id"`
	Name        string            `json:"name" yaml:"name"`
	Enabled     bool              `json:"enabled" yaml:"enabled"`
	WorkspaceID string            `json:"workspace_id,omitempty" yaml:"workspace_id,omitempty"`
	Scope       RuleScope         `json:"scope" yaml:"scope"`
	Conditions  []AlertCondition  `json:"conditions" yaml:"conditions"`
	Channels    []string          `json:"channels" yaml:"channels"`
	Severity    Severity          `json:"severity" yaml:"severity"`
	Cooldown    Duration          `json:"cooldown" yaml:"cooldown"`
	AutoResolve bool              `json:"auto_resolve" yaml:"auto_resolve"`
	Escalation  *EscalationPolicy `json:"escalation,omitempty" yaml:"escalation,omitempty"`
	CreatedAt   time.Time         `json:"created_at" yaml:"-"`
}

// UnknownChannel returns the first channel the rule names that does not exist,
// or "". Such a rule raises incidents but notifies nobody. Channels that
// previous, the stored version of the rule, already named are accepted: a rule
// whose channel was deleted later must still be editable.
func (r *AlertRule) UnknownChannel(previous *AlertRule, exists func(id string) bool) string {
	accepted := map[string]bool{}
	if previous != nil {
		for _, id := range previous.channelIDs() {
			accepted[id] = true
		}
	}
	for _, id := range r.channelIDs() {
		if !accepted[id] && !exists(id) {
			return id
		}
	}
	return ""
}

func (r *AlertRule) channelIDs() []string {
	ids := append([]string(nil), r.Channels...)
	if r.Escalation != nil {
		for _, stage := range r.Escalation.Stages {
			ids = append(ids, stage.Channels...)
		}
	}
	return ids
}

// RuleScope defines what souls the rule applies to
type RuleScope struct {
	Type       string   `json:"type" yaml:"type"` // all, tag, type, specific
	Tags       []string `json:"tags" yaml:"tags"`
	SoulTypes  []string `json:"soul_types" yaml:"soul_types"`
	SoulIDs    []string `json:"soul_ids" yaml:"soul_ids"`
	Workspaces []string `json:"workspaces" yaml:"workspaces"`
}

// AlertCondition defines the trigger condition for an alert
type AlertCondition struct {
	Type      string   `json:"type" yaml:"type"` // consecutive_failures, threshold, percentage, anomaly, compound, status_change, status_for, failure_rate, degraded, recovery
	Threshold int      `json:"threshold" yaml:"threshold"`
	Metric    string   `json:"metric" yaml:"metric"`
	Operator  string   `json:"operator" yaml:"operator"` // >, <, ==, >=, <=, !=
	Value     any      `json:"value" yaml:"value"`
	Window    Duration `json:"window" yaml:"window"`
	// Additional fields for status-based conditions
	From     string   `json:"from" yaml:"from"`         // for status_change
	To       string   `json:"to" yaml:"to"`             // for status_change
	Status   string   `json:"status" yaml:"status"`     // for status_for
	Duration Duration `json:"duration" yaml:"duration"` // for status_for
	// Fields for compound conditions (AND/OR of sub-conditions)
	SubConditions []AlertCondition `json:"sub_conditions,omitempty" yaml:"sub_conditions,omitempty"`
	Logic         string           `json:"logic" yaml:"logic"` // for compound: "and" or "or"
	// Fields for anomaly detection
	AnomalyStdDev float64 `json:"anomaly_std_dev,omitempty" yaml:"anomaly_std_dev,omitempty"` // standard deviations from mean
}

// ChannelConfig defines an alert notification channel
type ChannelConfig struct {
	Name    string `json:"name" yaml:"name"`
	Type    string `json:"type" yaml:"type"`                           // webhook, slack, discord, telegram, email, pagerduty, opsgenie, sms, ntfy
	Enabled *bool  `json:"enabled,omitempty" yaml:"enabled,omitempty"` // nil means enabled
	// ServerAlerts: also report problems of the AnubisWatch servers themselves.
	ServerAlerts bool             `json:"server_alerts,omitempty" yaml:"server_alerts,omitempty"`
	Webhook      *WebhookConfig   `json:"webhook,omitempty" yaml:"webhook,omitempty"`
	Slack        *SlackConfig     `json:"slack,omitempty" yaml:"slack,omitempty"`
	Discord      *DiscordConfig   `json:"discord,omitempty" yaml:"discord,omitempty"`
	Telegram     *TelegramConfig  `json:"telegram,omitempty" yaml:"telegram,omitempty"`
	Email        *EmailConfig     `json:"email,omitempty" yaml:"email,omitempty"`
	PagerDuty    *PagerDutyConfig `json:"pagerduty,omitempty" yaml:"pagerduty,omitempty"`
	OpsGenie     *OpsGenieConfig  `json:"opsgenie,omitempty" yaml:"opsgenie,omitempty"`
	SMS          *SMSConfig       `json:"sms,omitempty" yaml:"sms,omitempty"`
	Ntfy         *NtfyConfig      `json:"ntfy,omitempty" yaml:"ntfy,omitempty"`
}

// WebhookConfig for generic webhook notifications
type WebhookConfig struct {
	URL      string            `json:"url" yaml:"url"`
	Method   string            `json:"method" yaml:"method"`
	Headers  map[string]string `json:"headers" yaml:"headers"`
	Template string            `json:"template" yaml:"template"`
	// BodyTemplate is the documented name of Template.
	BodyTemplate string `json:"body_template,omitempty" yaml:"body_template,omitempty"`
}

// SlackConfig for Slack webhook notifications
type SlackConfig struct {
	WebhookURL        string   `json:"webhook_url" yaml:"webhook_url"`
	Channel           string   `json:"channel" yaml:"channel"`
	Username          string   `json:"username" yaml:"username"`
	IconEmoji         string   `json:"icon_emoji" yaml:"icon_emoji"`
	MentionOnCritical []string `json:"mention_on_critical" yaml:"mention_on_critical"`
}

// DiscordConfig for Discord webhook notifications
type DiscordConfig struct {
	WebhookURL string `json:"webhook_url" yaml:"webhook_url"`
	Username   string `json:"username" yaml:"username"`
	AvatarURL  string `json:"avatar_url" yaml:"avatar_url"`
}

// TelegramConfig for Telegram bot notifications
type TelegramConfig struct {
	BotToken            string `json:"bot_token" yaml:"bot_token"`
	ChatID              string `json:"chat_id" yaml:"chat_id"`
	ParseMode           string `json:"parse_mode" yaml:"parse_mode"`
	DisableNotification bool   `json:"disable_notification" yaml:"disable_notification"`
}

// EmailConfig for SMTP email notifications
type EmailConfig struct {
	SMTPHost        string   `json:"smtp_host" yaml:"smtp_host"`
	SMTPPort        int      `json:"smtp_port" yaml:"smtp_port"`
	StartTLS        bool     `json:"starttls" yaml:"starttls"`
	Username        string   `json:"username" yaml:"username"`
	Password        string   `json:"password" yaml:"password"`
	From            string   `json:"from" yaml:"from"`
	To              []string `json:"to" yaml:"to"`
	SubjectTemplate string   `json:"subject_template" yaml:"subject_template"`
}

// PagerDutyConfig for PagerDuty integration
type PagerDutyConfig struct {
	IntegrationKey string            `json:"integration_key" yaml:"integration_key"`
	SeverityMap    map[string]string `json:"severity_map" yaml:"severity_map"`
	AutoResolve    bool              `json:"auto_resolve" yaml:"auto_resolve"`
}

// OpsGenieConfig for OpsGenie integration
type OpsGenieConfig struct {
	APIKey      string            `json:"api_key" yaml:"api_key"`
	PriorityMap map[string]string `json:"priority_map" yaml:"priority_map"`
	Tags        []string          `json:"tags" yaml:"tags"`
	AutoClose   bool              `json:"auto_close" yaml:"auto_close"`
}

// SMSConfig for SMS notifications via Twilio/Vonage
type SMSConfig struct {
	Provider   string   `json:"provider" yaml:"provider"` // twilio, vonage
	AccountSID string   `json:"account_sid" yaml:"account_sid"`
	AuthToken  string   `json:"auth_token" yaml:"auth_token"`
	From       string   `json:"from" yaml:"from"`
	To         []string `json:"to" yaml:"to"`
	Template   string   `json:"template" yaml:"template"`
}

// NtfyConfig for Ntfy.sh notifications
type NtfyConfig struct {
	Server      string            `json:"server" yaml:"server"`
	Topic       string            `json:"topic" yaml:"topic"`
	PriorityMap map[string]string `json:"priority_map" yaml:"priority_map"`
	Auth        struct {
		Username string `json:"username" yaml:"username"`
		Password string `json:"password" yaml:"password"`
	} `json:"auth" yaml:"auth"`
}

// AlertChannel represents a notification destination
type AlertChannel struct {
	ID      string           `json:"id" yaml:"id"`
	Name    string           `json:"name" yaml:"name"`
	Type    AlertChannelType `json:"type" yaml:"type"`
	Enabled bool             `json:"enabled" yaml:"enabled"`
	// ServerAlerts: also report problems of the AnubisWatch servers themselves.
	ServerAlerts bool                   `json:"server_alerts,omitempty" yaml:"server_alerts,omitempty"`
	WorkspaceID  string                 `json:"workspace_id,omitempty" yaml:"workspace_id,omitempty"`
	Config       map[string]interface{} `json:"config" yaml:"config"`
	Filters      []AlertFilter          `json:"filters" yaml:"filters"`
	RateLimit    RateLimitConfig        `json:"rate_limit" yaml:"rate_limit"`
	RetryPolicy  RetryPolicyConfig      `json:"retry_policy" yaml:"retry_policy"`
	CreatedAt    time.Time              `json:"created_at" yaml:"-"`
	UpdatedAt    time.Time              `json:"updated_at" yaml:"-"`
}

// AlertChannelType identifies the notification mechanism
type AlertChannelType string

const (
	ChannelEmail     AlertChannelType = "email"
	ChannelSlack     AlertChannelType = "slack"
	ChannelDiscord   AlertChannelType = "discord"
	ChannelTelegram  AlertChannelType = "telegram"
	ChannelPagerDuty AlertChannelType = "pagerduty"
	ChannelOpsGenie  AlertChannelType = "opsgenie"
	ChannelNtfy      AlertChannelType = "ntfy"
	ChannelWebHook   AlertChannelType = "webhook"
	ChannelSMS       AlertChannelType = "sms"
	ChannelMCP       AlertChannelType = "mcp"
)

// AlertFilter determines when alerts are sent through a channel
type AlertFilter struct {
	Field    string   `json:"field" yaml:"field"`
	Operator string   `json:"operator" yaml:"operator"`
	Value    string   `json:"value" yaml:"value"`
	Values   []string `json:"values" yaml:"values"`
}

// RateLimitConfig controls alert flooding
type RateLimitConfig struct {
	Enabled     bool     `json:"enabled" yaml:"enabled"`
	MaxAlerts   int      `json:"max_alerts" yaml:"max_alerts"`
	Window      Duration `json:"window" yaml:"window"`
	GroupingKey string   `json:"grouping_key" yaml:"grouping_key"`
}

// RetryPolicyConfig controls failed delivery retries
type RetryPolicyConfig struct {
	MaxRetries  int      `json:"max_retries" yaml:"max_retries"`
	InitialWait Duration `json:"initial_wait" yaml:"initial_wait"`
	MaxWait     Duration `json:"max_wait" yaml:"max_wait"`
	Backoff     string   `json:"backoff" yaml:"backoff"`
}

// AlertEvent represents a single alert notification
type AlertEvent struct {
	// RuleID identifies the rule that produced this event. The dedup window is
	// keyed by (rule, soul, status), so the dispatch path needs the rule to
	// release that entry when an alert could not be delivered.
	RuleID string `json:"rule_id,omitempty" yaml:"-"`
	// Kind is empty for rule alerts, or AlertKindFlappingStarted /
	// AlertKindFlappingStopped for flap notifications, which are
	// deduplicated separately from status alerts.
	Kind         string            `json:"kind,omitempty" yaml:"-"`
	ID           string            `json:"id"`
	ChannelID    string            `json:"channel_id"`
	ChannelType  AlertChannelType  `json:"channel_type"`
	SoulID       string            `json:"soul_id"`
	SoulName     string            `json:"soul_name"`
	SoulType     CheckType         `json:"soul_type,omitempty"` // "journey" for a journey
	WorkspaceID  string            `json:"workspace_id"`
	Status       SoulStatus        `json:"status"`
	PrevStatus   SoulStatus        `json:"prev_status"`
	Judgment     *Judgment         `json:"judgment"`
	Message      string            `json:"message"`
	Details      map[string]string `json:"details"`
	Severity     Severity          `json:"severity"`
	Timestamp    time.Time         `json:"timestamp"`
	Acknowledged bool              `json:"acknowledged"`
	Resolved     bool              `json:"resolved"`
	// Breach marks an alert about a monitor that is up: it is slow, or its
	// certificate expires soon. Without it such an alert, whose Status is
	// alive, looks like a recovery.
	Breach bool `json:"breach,omitempty"`
	// AlsoNotify names channels besides the rule's own: a recovery also goes
	// to those the outage was escalated to.
	AlsoNotify []string `json:"-"`
	// Recovered is the severity of the incident a recovery ends. Severity
	// filters go by it: a channel told of a critical outage hears its end,
	// though a recovery itself is only information.
	Recovered Severity `json:"-"`
	// Claimed marks an event that holds its rule's cooldown entry.
	Claimed    bool       `json:"-"`
	AckedAt    *time.Time `json:"acked_at,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// IsRecovery reports whether the event says that all is well again. A
// "flapping started" notice does not, even if the monitor is up at that moment.
func (e *AlertEvent) IsRecovery() bool {
	return e.Status == SoulAlive && !e.Breach && e.Kind != AlertKindFlappingStarted
}

// AlertHistory tracks sent alerts for deduplication and rate limiting
type AlertHistory struct {
	Mu      sync.RWMutex
	Entries map[string]*AlertHistoryEntry
}

// AlertHistoryEntry tracks when alerts were sent
type AlertHistoryEntry struct {
	Key        string     `json:"key"`
	ChannelID  string     `json:"channel_id"`
	Count      int        `json:"count"`
	FirstSent  time.Time  `json:"first_sent"`
	LastSent   time.Time  `json:"last_sent"`
	SoulStatus SoulStatus `json:"soul_status"`
}

// NotificationResult tracks delivery status
type NotificationResult struct {
	Success   bool          `json:"success"`
	Error     string        `json:"error,omitempty"`
	ChannelID string        `json:"channel_id"`
	Timestamp time.Time     `json:"timestamp"`
	Duration  time.Duration `json:"duration"`
	Attempt   int           `json:"attempt"`
}

// AlertManagerStats tracks alert system performance
type AlertManagerStats struct {
	TotalAlerts               uint64            `json:"total_alerts"`
	SentAlerts                uint64            `json:"sent_alerts"`
	FailedAlerts              uint64            `json:"failed_alerts"`
	AcknowledgedAlerts        uint64            `json:"acknowledged_alerts"`
	ResolvedAlerts            uint64            `json:"resolved_alerts"`
	RateLimitedAlerts         uint64            `json:"rate_limited_alerts"`
	FilteredAlerts            uint64            `json:"filtered_alerts"`
	QueuePending              int               `json:"queue_pending"`
	QueueCapacity             int               `json:"queue_capacity"`
	QueueDropped              uint64            `json:"queue_dropped"`
	OutboxPersistFailed       uint64            `json:"outbox_persist_failed"`
	OutboxPending             int64             `json:"outbox_pending"`
	TransitionRetriesPending  int               `json:"transition_retries_pending"`
	TransitionRetriesCapacity int               `json:"transition_retries_capacity"`
	TransitionRetriesDropped  uint64            `json:"transition_retries_dropped"`
	ActiveIncidents           int               `json:"active_incidents"`
	LastAlertTime             time.Time         `json:"last_alert_time"`
	VerdictsBySeverity        map[string]uint64 `json:"verdicts_by_severity"`
}

// Incident represents an active or resolved alert incident
type Incident struct {
	ID              string         `json:"id"`
	RuleID          string         `json:"rule_id"`
	SoulID          string         `json:"soul_id"`
	SoulName        string         `json:"soul_name,omitempty"`
	SoulType        CheckType      `json:"soul_type,omitempty"` // "journey" for a journey
	WorkspaceID     string         `json:"workspace_id"`
	Status          IncidentStatus `json:"status"`
	Severity        Severity       `json:"severity"`
	StartedAt       time.Time      `json:"started_at"`
	AckedAt         *time.Time     `json:"acked_at,omitempty"`
	ResolvedAt      *time.Time     `json:"resolved_at,omitempty"`
	AckedBy         string         `json:"acked_by,omitempty"`
	ResolvedBy      string         `json:"resolved_by,omitempty"`
	Notes           []IncidentNote `json:"notes"`
	Events          []AlertEvent   `json:"events"`
	EscalationLevel int            `json:"escalation_level"`
	LastEscalatedAt *time.Time     `json:"last_escalated_at,omitempty"`
}

// IncidentRetention is how long an incident is kept after it was resolved. It
// covers every report period of a year that ends now. Open incidents are kept
// whatever their age.
const IncidentRetention = 366 * 24 * time.Hour

// Expired reports whether the incident was resolved longer ago than
// IncidentRetention.
func (i *Incident) Expired(now time.Time) bool {
	return i.Status == IncidentResolved && i.ResolvedAt != nil && now.Sub(*i.ResolvedAt) > IncidentRetention
}

// IncidentNote is a user annotation on an incident
type IncidentNote struct {
	Author    string    `json:"author"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// ShouldNotify determines if an alert should be sent based on filters
func (c *AlertChannel) ShouldNotify(event *AlertEvent) bool {
	if !c.Enabled {
		return false
	}

	for _, filter := range c.Filters {
		if !filter.Matches(event) {
			return false
		}
	}

	return true
}

// Matches checks if an event matches the filter
func (f *AlertFilter) Matches(event *AlertEvent) bool {
	value := ""
	switch f.Field {
	case "status":
		value = string(event.Status)
	case "type":
		value = string(event.ChannelType)
	case "severity":
		value = string(event.Severity)
		if event.Recovered != "" {
			value = string(event.Recovered)
		}
	case "soul_id":
		value = event.SoulID
	default:
		var found bool
		value, found = event.Details[f.Field]
		if !found && (f.Operator == "eq" || f.Operator == "in" || f.Operator == "contains") {
			return false
		}
	}

	switch f.Operator {
	case "eq":
		return value == f.Value
	case "ne":
		return value != f.Value
	case "in":
		for _, v := range f.Values {
			if value == v {
				return true
			}
		}
		return false
	case "not_in":
		for _, v := range f.Values {
			if value == v {
				return false
			}
		}
		return true
	case "contains":
		return strings.Contains(value, f.Value)
	default:
		return true
	}
}

// Validate checks if the alert channel configuration is valid
func (c *AlertChannel) Validate() error {
	if c.ID == "" {
		return &ValidationError{Field: "id", Message: "channel ID is required"}
	}
	if c.Name == "" {
		return &ValidationError{Field: "name", Message: "channel name is required"}
	}
	if c.Type == "" {
		return &ValidationError{Field: "type", Message: "channel type is required"}
	}
	// The servers belong to whoever runs them, not to every workspace on them.
	if c.ServerAlerts && c.WorkspaceID != "" && c.WorkspaceID != "default" {
		return &ValidationError{Field: "server_alerts", Message: "only a channel of the default workspace can report server problems"}
	}
	return nil
}

// Validate checks if the alert rule configuration is valid.
func (r AlertRule) Validate() error {
	return r.validate(0)
}

// ThresholdMetrics and AnomalyMetrics list the metrics those condition types
// can measure; an empty metric means latency. The alert engine never fires on
// any other metric. latency_ms and tls_expiry_days are what the dashboard sends.
var (
	ThresholdMetrics = []string{"latency", "latency_ms", "duration", "status_code", "tls_expiry_days", "tls_days_until_expiry"}
	AnomalyMetrics   = []string{"latency", "latency_ms", "duration", "status_code"}
	// PercentageMetrics: an empty metric means failure_rate.
	PercentageMetrics = []string{"failure_rate", "uptime_percent", "packet_loss_percent"}
)

// NumericValue returns what a condition compares its metric with: Value, or
// Threshold when Value is unset or zero. Value is a number of any type, since
// YAML and JSON decode them differently, or a string holding a number or a
// duration such as "500ms", which counts in milliseconds. ok is false for
// anything else.
func (c AlertCondition) NumericValue() (value float64, ok bool) {
	switch v := c.Value.(type) {
	case nil:
	case float64:
		value = v
	case int:
		value = float64(v)
	case int64:
		value = float64(v)
	case uint64:
		value = float64(v)
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			break
		}
		if number, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
			value = number
		} else if d, err := time.ParseDuration(text); err == nil {
			value = float64(d) / float64(time.Millisecond)
		} else {
			return 0, false
		}
	default:
		return 0, false
	}
	if value == 0 {
		value = float64(c.Threshold)
	}
	return value, true
}

// ValidateMetrics rejects conditions that can never fire, including those
// nested in compound conditions: a metric the alert engine cannot measure, a
// value it cannot compare with, a status that does not exist.
// The API calls it on every rule write. Config loading only warns, so an
// existing config file with such a rule does not stop the server from starting.
func (r AlertRule) ValidateMetrics() error {
	return validateConditionMetrics(r.Conditions, "conditions")
}

func validateConditionMetrics(conds []AlertCondition, path string) error {
	for i, cond := range conds {
		field := fmt.Sprintf("%s[%d]", path, i)
		switch {
		case cond.Threshold < 0:
			return &ValidationError{Field: field + ".threshold", Message: "threshold cannot be negative"}
		case cond.Type == "status_for" && cond.Duration.Duration < 0:
			return &ValidationError{Field: field + ".duration", Message: "duration cannot be negative"}
		case (cond.Type == "failure_rate" || cond.Type == "percentage") && cond.Window.Duration < 0:
			return &ValidationError{Field: field + ".window", Message: "window cannot be negative"}
		case cond.Type == "compound" && cond.Logic == "at_least" && cond.Threshold > len(cond.SubConditions):
			return &ValidationError{Field: field + ".threshold", Message: "threshold exceeds the number of conditions"}
		}
		var supported []string
		switch cond.Type {
		case "status_change", "status_for":
			for _, s := range []struct{ name, status string }{{"from", cond.From}, {"to", cond.To}, {"status", cond.Status}} {
				if (s.name == "status") != (cond.Type == "status_for") {
					continue
				}
				if s.status == "" && cond.Type == "status_change" {
					continue // any status
				}
				if !slices.Contains(conditionStatuses, SoulStatus(s.status)) {
					return &ValidationError{Field: field + "." + s.name,
						Message: fmt.Sprintf("unknown status %q (use alive, degraded, dead or unknown)", s.status)}
				}
			}
			continue
		case "percentage":
			supported = PercentageMetrics
		case "threshold":
			supported = ThresholdMetrics
		case "anomaly":
			supported = AnomalyMetrics
		case "compound":
			if len(cond.SubConditions) == 0 {
				return &ValidationError{Field: field + ".sub_conditions", Message: "a compound condition needs sub_conditions"}
			}
			if err := validateConditionMetrics(cond.SubConditions, field+".sub_conditions"); err != nil {
				return err
			}
			continue
		default:
			if !validConditionTypes[cond.Type] {
				return &ValidationError{Field: field + ".type", Message: fmt.Sprintf("invalid condition type: %s", cond.Type)}
			}
			continue
		}
		if cond.Metric != "" && !slices.Contains(supported, cond.Metric) {
			return &ValidationError{
				Field: field + ".metric",
				Message: fmt.Sprintf("unsupported metric %q for a %s condition (supported: %s)",
					cond.Metric, cond.Type, strings.Join(supported, ", ")),
			}
		}
		if _, ok := cond.NumericValue(); !ok {
			return &ValidationError{Field: field + ".value",
				Message: fmt.Sprintf("%v is neither a number nor a duration such as \"500ms\"", cond.Value)}
		}
	}
	return nil
}

// conditionStatuses are the statuses a check can have.
var conditionStatuses = []SoulStatus{SoulAlive, SoulDegraded, SoulDead, SoulUnknown}

var validConditionTypes = map[string]bool{
	"consecutive_failures": true, "threshold": true, "percentage": true,
	"anomaly": true, "compound": true, "status_change": true, "status_for": true, "failure_rate": true,
	"degraded": true, "recovery": true,
}

// validate validates the channel configuration
func (c ChannelConfig) validate(index int) error {
	if c.Name == "" {
		return &ConfigError{Field: fmt.Sprintf("channels[%d].name", index), Message: "name is required"}
	}
	if c.Type == "" {
		return &ConfigError{Field: fmt.Sprintf("channels[%d].type", index), Message: "type is required"}
	}

	validTypes := map[string]bool{
		"webhook": true, "slack": true, "discord": true, "telegram": true,
		"email": true, "pagerduty": true, "opsgenie": true, "sms": true, "ntfy": true,
	}
	if !validTypes[c.Type] {
		return &ConfigError{Field: fmt.Sprintf("channels[%d].type", index), Message: fmt.Sprintf("invalid channel type: %s", c.Type)}
	}

	// Type-specific validation
	switch c.Type {
	case "webhook":
		if c.Webhook == nil || c.Webhook.URL == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].webhook.url", index), Message: "webhook URL is required"}
		}
	case "slack":
		if c.Slack == nil || c.Slack.WebhookURL == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].slack.webhook_url", index), Message: "Slack webhook URL is required"}
		}
	case "discord":
		if c.Discord == nil || c.Discord.WebhookURL == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].discord.webhook_url", index), Message: "Discord webhook URL is required"}
		}
	case "telegram":
		if c.Telegram == nil || c.Telegram.BotToken == "" || c.Telegram.ChatID == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].telegram", index), Message: "telegram bot_token and chat_id are required"}
		}
	case "email":
		if c.Email == nil || c.Email.SMTPHost == "" || c.Email.From == "" || len(c.Email.To) == 0 {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].email", index), Message: "email smtp_host, from, and to are required"}
		}
	case "pagerduty":
		if c.PagerDuty == nil || c.PagerDuty.IntegrationKey == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].pagerduty.integration_key", index), Message: "PagerDuty integration key is required"}
		}
	case "opsgenie":
		if c.OpsGenie == nil || c.OpsGenie.APIKey == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].opsgenie.api_key", index), Message: "OpsGenie API key is required"}
		}
	case "ntfy":
		if c.Ntfy == nil || c.Ntfy.Topic == "" {
			return &ConfigError{Field: fmt.Sprintf("channels[%d].ntfy.topic", index), Message: "ntfy topic is required"}
		}
	}
	return nil
}

// validate validates the alert rule configuration
func (r AlertRule) validate(index int) error {
	if r.Name == "" {
		return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].name", index), Message: "name is required"}
	}
	if len(r.Conditions) == 0 {
		return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].conditions", index), Message: "at least one condition is required"}
	}
	if len(r.Channels) == 0 {
		return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].channels", index), Message: "at least one channel is required"}
	}

	for j, cond := range r.Conditions {
		if cond.Type == "" {
			return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].conditions[%d].type", index, j), Message: "condition type is required"}
		}
		if !validConditionTypes[cond.Type] {
			return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].conditions[%d].type", index, j), Message: fmt.Sprintf("invalid condition type: %s", cond.Type)}
		}
		if cond.Threshold < 0 {
			return &ConfigError{Field: fmt.Sprintf("verdicts.rules[%d].conditions[%d].threshold", index, j), Message: "threshold cannot be negative"}
		}
	}
	return nil
}

// MaintenanceWindow represents a scheduled maintenance period
type MaintenanceWindow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"` // always sent, "" when unset
	SoulIDs     []string  `json:"soul_ids,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	WorkspaceID string    `json:"workspace_id"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	Recurring   string    `json:"recurring,omitempty"` // "", "daily", "weekly", "monthly"
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// IsActive checks if the maintenance window is currently active
func (m *MaintenanceWindow) IsActive(now time.Time) bool {
	if !m.Enabled || now.Before(m.StartTime) || m.EndTime.Before(m.StartTime) {
		return false
	}
	if !now.After(m.EndTime) {
		return true
	}

	localNow := now.In(m.StartTime.Location())
	year, month, day := localNow.Date()
	hour, minute, second := m.StartTime.Clock()
	nanosecond := m.StartTime.Nanosecond()
	var start time.Time
	switch m.Recurring {
	case "daily":
		start = time.Date(year, month, day, hour, minute, second, nanosecond, m.StartTime.Location())
		if start.After(now) {
			start = start.AddDate(0, 0, -1)
		}
	case "weekly":
		daysSinceStart := (int(localNow.Weekday()) - int(m.StartTime.Weekday()) + 7) % 7
		start = time.Date(year, month, day-daysSinceStart, hour, minute, second, nanosecond, m.StartTime.Location())
		if start.After(now) {
			start = start.AddDate(0, 0, -7)
		}
	case "monthly":
		start = m.monthlyStart(year, month)
		if start.After(now) {
			start = m.monthlyStart(year, month-1)
		}
	default:
		return false
	}

	return !start.Before(m.StartTime) && !now.Before(start) && !now.After(start.Add(m.EndTime.Sub(m.StartTime)))
}

func (m *MaintenanceWindow) monthlyStart(year int, month time.Month) time.Time {
	day := m.StartTime.Day()
	// Keep month-end schedules in the target month instead of overflowing into the next.
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	hour, minute, second := m.StartTime.Clock()
	return time.Date(year, month, day, hour, minute, second, m.StartTime.Nanosecond(), m.StartTime.Location())
}

// AppliesTo reports whether the window targets soul: same workspace (empty
// means "default" on either side) and either an untargeted window, a listed
// soul ID, or a shared tag. It does not check whether the window is active.
func (m *MaintenanceWindow) AppliesTo(soul *Soul) bool {
	if m == nil || soul == nil {
		return false
	}
	windowWS, soulWS := m.WorkspaceID, soul.WorkspaceID
	if windowWS == "" {
		windowWS = "default"
	}
	if soulWS == "" {
		soulWS = "default"
	}
	if windowWS != soulWS {
		return false
	}
	if len(m.SoulIDs) == 0 && len(m.Tags) == 0 {
		return true
	}
	for _, id := range m.SoulIDs {
		if id == soul.ID {
			return true
		}
	}
	for _, windowTag := range m.Tags {
		for _, soulTag := range soul.Tags {
			if windowTag == soulTag {
				return true
			}
		}
	}
	return false
}

// SoulInMaintenance reports whether any of windows is active at now and
// applies to soul. Callers listing many souls fetch the windows once and pass
// them here per soul.
func SoulInMaintenance(windows []*MaintenanceWindow, soul *Soul, now time.Time) bool {
	for _, window := range windows {
		if window != nil && window.IsActive(now) && window.AppliesTo(soul) {
			return true
		}
	}
	return false
}
