package alert

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// truncate shortens text to at most limit characters. Characters outside the
// basic plane count twice, as the services that set such limits count them.
func truncate(text string, limit int) string {
	if len(text) <= limit || len(utf16.Encode([]rune(text))) <= limit {
		return text
	}
	size := 0
	for i, r := range text {
		size += max(utf16.RuneLen(r), 1)
		if size > limit-1 {
			return text[:i] + "…"
		}
	}
	return text
}

// orDash replaces an empty text where a service insists on one.
func orDash(text string) string {
	if strings.TrimSpace(text) == "" {
		return "-"
	}
	return text
}

// eventLabel names the event for the person who reads the alert.
func eventLabel(event *core.AlertEvent) string {
	if event.Breach {
		return "Alert"
	}
	return statusLabel(event.Status)
}

// eventEmoji is the sign in front of a chat message.
func eventEmoji(event *core.AlertEvent, byStatus func(core.SoulStatus) string) string {
	if event.Breach {
		return "⚠️"
	}
	return byStatus(event.Status)
}

// eventState is the status in lower case, for short texts.
func eventState(event *core.AlertEvent) string {
	if event.Breach {
		return "alerting"
	}
	return string(event.Status)
}

var placeholder = regexp.MustCompile(`\{\{-?\s*\.([A-Za-z.]+)\s*-?\}\}`)

// renderTemplate fills the placeholders of an operator's template, for example
// {{ .Soul.Name }} or {{.Status}}. Unknown ones stay as they are.
func renderTemplate(template string, event *core.AlertEvent, status string, escape func(string) string) string {
	at := event.Timestamp.Format(time.RFC3339)
	values := map[string]string{
		"SoulName": event.SoulName, "Soul.Name": event.SoulName, "Soul.ID": event.SoulID, "Soul.Type": string(event.SoulType),
		"Status": status, "Judgment.Status": status,
		"Message": event.Message, "Judgment.Message": event.Message,
		"Time": at, "Judgment.Timestamp": at,
		"Severity": string(event.Severity),
	}
	return placeholder.ReplaceAllStringFunc(template, func(match string) string {
		value, ok := values[placeholder.FindStringSubmatch(match)[1]]
		if !ok {
			return match
		}
		if escape != nil {
			value = escape(value)
		}
		return value
	})
}

// jsonText escapes text for use inside a JSON string.
func jsonText(text string) string {
	data, err := json.Marshal(text)
	if err != nil {
		return text
	}
	return string(data[1 : len(data)-1])
}

// renderBody renders a webhook body. If the template is JSON, values are
// escaped: an error message with a quote would otherwise break the document.
func renderBody(template string, event *core.AlertEvent) string {
	if escaped := renderTemplate(template, event, string(event.Status), jsonText); json.Valid([]byte(escaped)) {
		return escaped
	}
	return renderTemplate(template, event, string(event.Status), nil)
}

// mapped looks an alert's severity up in one of the channel's *_map settings.
func mapped(config map[string]any, key string, severity core.Severity) string {
	switch m := config[key].(type) {
	case map[string]any:
		value, _ := m[string(severity)].(string)
		return strings.TrimSpace(value)
	case map[string]string:
		return strings.TrimSpace(m[string(severity)])
	}
	return ""
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
var slackMember = regexp.MustCompile(`^[UW][A-Z0-9]{6,}$`)
var slackGroup = regexp.MustCompile(`^S[A-Z0-9]{6,}$`)

// slackMentions renders mention_on_critical: member and group IDs and the
// words here, channel and everyone need Slack's own notation; other names are
// linked by Slack itself (link_names).
func slackMentions(config map[string]any) string {
	list, _ := config["mention_on_critical"].([]any)
	var out []string
	for _, entry := range list {
		text, _ := entry.(string)
		text = strings.TrimSpace(text)
		name := strings.TrimPrefix(text, "@")
		switch {
		case name == "":
		case strings.HasPrefix(text, "<"):
			out = append(out, text)
		case name == "here" || name == "channel" || name == "everyone":
			out = append(out, "<!"+name+">")
		case slackMember.MatchString(name):
			out = append(out, "<@"+name+">")
		case slackGroup.MatchString(name):
			out = append(out, "<!subteam^"+name+">")
		default:
			out = append(out, "@"+name)
		}
	}
	return strings.Join(out, " ")
}

// recipients reads the "to" list of a channel.
func recipients(config map[string]any) []string {
	list, _ := config["to"].([]any)
	var out []string
	for _, entry := range list {
		if to, ok := entry.(string); ok && strings.TrimSpace(to) != "" {
			out = append(out, strings.TrimSpace(to))
		}
	}
	return out
}
