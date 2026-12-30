package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The dispatchers talk to services that reject what breaks their limits. These
// tests answer in their place, without a network: provider replies with a status
// and a body to every request the shared client makes.

type sentRequest struct {
	url  *url.URL
	body string
	head http.Header
}

type provider struct {
	reply func(sentRequest) (int, string)
	sent  []sentRequest
}

func (p *provider) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	s := sentRequest{req.URL, string(body), req.Header}
	p.sent = append(p.sent, s)
	status, text := p.reply(s)
	return &http.Response{StatusCode: status, Header: http.Header{}, Request: req,
		Body: io.NopCloser(strings.NewReader(text))}, nil
}

func answerWith(t *testing.T, reply func(sentRequest) (int, string)) *provider {
	t.Helper()
	resetSharedHTTPClient(t)
	client := getHTTPClient()
	p := &provider{reply: reply}
	client.Transport = p
	return p
}

func always(status int, body string) func(sentRequest) (int, string) {
	return func(sentRequest) (int, string) { return status, body }
}

func sendVia(t *testing.T, kind core.AlertChannelType, config map[string]any, event core.AlertEvent) error {
	t.Helper()
	m := NewManager(nil, newTestLogger())
	return m.dispatchers[kind].Send(context.Background(), &event, &core.AlertChannel{ID: "c", Name: "c", Type: kind, Enabled: true, Config: config})
}

func downEvent(message string) core.AlertEvent {
	return core.AlertEvent{ID: "e", RuleID: "r", SoulID: "s", SoulName: "Ödeme Şubesi", Status: core.SoulDead,
		PrevStatus: core.SoulAlive, Severity: core.SeverityCritical, Message: message, Timestamp: time.Unix(1700000000, 0).UTC()}
}

func jsonBody(t *testing.T, s sentRequest) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(s.body), &out); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, s.body)
	}
	return out
}

// Opsgenie answers 202 to a created alert. That counted as a failure, so every
// alert was sent again for 24 hours and the channel was shown as broken.
func TestOpsgenieAcceptedAlertIsDelivered(t *testing.T) {
	key := map[string]any{"api_key": "k"}
	answerWith(t, always(202, `{"result":"Request will be processed"}`))
	if err := sendVia(t, core.ChannelOpsGenie, key, downEvent("down")); err != nil {
		t.Errorf("202 Accepted reported as a failure: %v", err)
	}
	answerWith(t, always(422, `{}`))
	if err := sendVia(t, core.ChannelOpsGenie, key, downEvent("down")); err == nil {
		t.Error("control: a rejected alert was reported as delivered")
	}
}

// A redirect is not followed, so nobody received the alert behind it.
func TestWebhookRedirectIsNotADelivery(t *testing.T) {
	config := map[string]any{"url": "http://1.1.1.1/hook"}
	for _, status := range []int{301, 302, 307, 308} {
		answerWith(t, always(status, ""))
		if err := sendVia(t, core.ChannelWebHook, config, downEvent("down")); err == nil {
			t.Errorf("HTTP %d: the alert went nowhere but counts as delivered", status)
		}
	}
	answerWith(t, always(204, ""))
	if err := sendVia(t, core.ChannelWebHook, config, downEvent("down")); err != nil {
		t.Errorf("control: 204 failed: %v", err)
	}
}

// Twilio sends one message per request and takes a single To.
func TestTwilioReachesEveryRecipient(t *testing.T) {
	config := map[string]any{"account_sid": "AC1", "auth_token": "t", "from": "+15550000000",
		"to": []any{"+15550000001", "+15550000002"}}
	got := map[string]int{}
	reply := func(s sentRequest) (int, string) {
		form, _ := url.ParseQuery(s.body)
		if len(utf16.Encode([]rune(form.Get("Body")))) > 1600 || form.Get("To") == "+15550000009" {
			return 400, `{"code":21617}`
		}
		got[form.Get("To")]++ // further To values are ignored
		return 201, `{}`
	}
	answerWith(t, reply)
	if err := sendVia(t, core.ChannelSMS, config, downEvent("down")); err != nil {
		t.Fatal(err)
	}
	if got["+15550000001"] != 1 || got["+15550000002"] != 1 {
		t.Errorf("messages per recipient = %v, want one each", got)
	}

	got = map[string]int{}
	config["to"] = []any{"+15550000009", "+15550000002"}
	answerWith(t, reply)
	if err := sendVia(t, core.ChannelSMS, config, downEvent("down")); err != nil || got["+15550000002"] != 1 {
		t.Errorf("one number Twilio refuses: err=%v, messages=%v; the other must get exactly one", err, got)
	}
	config["to"] = []any{"+15550000009"}
	if err := sendVia(t, core.ChannelSMS, config, downEvent("down")); err == nil {
		t.Error("control: nobody was reached, but the alert counts as delivered")
	}
	config["to"] = []any{"+15550000001"}
	if err := sendVia(t, core.ChannelSMS, config, downEvent(strings.Repeat("ş", 3000))); err != nil {
		t.Errorf("a long message is refused: %v", err)
	}
}

// Vonage answers 200 and puts the failure into the body.
func TestVonageFailureInsideA200(t *testing.T) {
	config := map[string]any{"provider": "vonage", "api_key": "k", "api_secret": "s", "from": "Anubis", "to": []any{"15550000001"}}
	answerWith(t, always(200, `{"message-count":"1","messages":[{"status":"4","error-text":"Bad Credentials"}]}`))
	if err := sendVia(t, core.ChannelSMS, config, downEvent("down")); err == nil {
		t.Error("Bad Credentials counts as delivered")
	}
	p := answerWith(t, always(200, `{"message-count":"1","messages":[{"status":"0"}]}`))
	if err := sendVia(t, core.ChannelSMS, config, downEvent("down")); err != nil {
		t.Errorf("control: %v", err)
	}
	if got := jsonBody(t, p.sent[0])["type"]; got != "unicode" {
		t.Errorf("type = %v; without unicode Turkish letters arrive as question marks", got)
	}
}

// discordRefuses applies Discord's documented embed limits.
func discordRefuses(s sentRequest) (int, string) {
	var p discordPayload
	if json.Unmarshal([]byte(s.body), &p) != nil {
		return 400, ""
	}
	size := func(v string) int { return len(utf16.Encode([]rune(v))) }
	e := p.Embeds[0]
	if size(p.Content) > 2000 || size(e.Title) > 256 || size(e.Description) > 4096 {
		return 400, ""
	}
	for _, f := range e.Fields {
		if f.Name == "" || f.Value == "" || size(f.Name) > 256 || size(f.Value) > 1024 {
			return 400, ""
		}
	}
	return 204, ""
}

// A certificate that does not verify is reported without protocol and cipher.
// Discord refuses an embed with an empty field, so an expired certificate
// never reached the channel.
func TestDiscordAcceptsAnExpiredCertificateAlert(t *testing.T) {
	config := map[string]any{"webhook_url": "https://1.1.1.1/x"}
	m := NewManager(nil, newTestLogger())
	answerWith(t, discordRefuses)
	event := downEvent("Certificate expired 3 days ago")
	event.Details = m.extractDetails(&core.Judgment{TLSInfo: &core.TLSInfo{Protocol: "TLS1.3", CipherSuite: "x", DaysUntilExpiry: 3}})
	if err := sendVia(t, core.ChannelDiscord, config, event); err != nil {
		t.Fatalf("control: %v", err)
	}
	event.Details = m.extractDetails(&core.Judgment{TLSInfo: &core.TLSInfo{DaysUntilExpiry: -3}})
	if err := sendVia(t, core.ChannelDiscord, config, event); err != nil {
		t.Errorf("expired certificate: %v", err)
	}
	if err := sendVia(t, core.ChannelDiscord, config, downEvent(strings.Repeat("x", 5000))); err != nil {
		t.Errorf("long message: %v", err)
	}
	event.SoulName = strings.Repeat("ş", 1100)
	if err := sendVia(t, core.ChannelDiscord, config, event); err != nil {
		t.Errorf("long name: %v", err)
	}
}

func TestLongMessagesStayInsideProviderLimits(t *testing.T) {
	long := downEvent(strings.Repeat("ş_", 3000))
	limit := func(field string, max int, ok int) func(sentRequest) (int, string) {
		return func(s sentRequest) (int, string) {
			var p map[string]any
			_ = json.Unmarshal([]byte(s.body), &p)
			if inner, isMap := p["payload"].(map[string]any); isMap {
				p = inner
			}
			text, _ := p[field].(string)
			if n := len(utf16.Encode([]rune(strings.ReplaceAll(text, `\_`, "_")))); n == 0 || n > max {
				return 400, ""
			}
			return ok, "{}"
		}
	}
	for _, tc := range []struct {
		kind   core.AlertChannelType
		config map[string]any
		reply  func(sentRequest) (int, string)
	}{
		{core.ChannelTelegram, map[string]any{"bot_token": "t", "chat_id": "1"}, limit("text", 4096, 200)},
		{core.ChannelPagerDuty, map[string]any{"integration_key": "k"}, limit("summary", 1024, 202)},
		{core.ChannelOpsGenie, map[string]any{"api_key": "k"}, limit("message", 130, 200)},
	} {
		answerWith(t, tc.reply)
		if err := sendVia(t, tc.kind, tc.config, downEvent("down")); err != nil {
			t.Errorf("control %s: %v", tc.kind, err)
		}
		if err := sendVia(t, tc.kind, tc.config, long); err != nil {
			t.Errorf("%s refuses a long message: %v", tc.kind, err)
		}
	}
}

// Options of the documentation and the shipped example configuration.
func TestDocumentedChannelOptionsAreHonoured(t *testing.T) {
	t.Run("slack channel and mention", func(t *testing.T) {
		p := answerWith(t, always(200, "ok"))
		config := map[string]any{"webhook_url": "https://1.1.1.1/x", "channel": "#ops-alerts",
			"mention_on_critical": []any{"@oncall-team", "@here", "U012ABCDEF"}}
		if err := sendVia(t, core.ChannelSlack, config, downEvent("a <b> & c")); err != nil {
			t.Fatal(err)
		}
		got := jsonBody(t, p.sent[0])
		text, _ := got["text"].(string)
		if got["channel"] != "#ops-alerts" {
			t.Errorf("channel = %v", got["channel"])
		}
		for _, want := range []string{"@oncall-team", "<!here>", "<@U012ABCDEF>"} {
			if !strings.Contains(text, want) {
				t.Errorf("text %q does not mention %s", text, want)
			}
		}
		warning := downEvent("slow")
		warning.Severity = core.SeverityWarning
		_ = sendVia(t, core.ChannelSlack, config, warning)
		if strings.Contains(p.sent[1].body, "oncall") {
			t.Error("control: a warning mentions the on-call team")
		}
	})
	t.Run("pagerduty severity_map", func(t *testing.T) {
		p := answerWith(t, always(202, "{}"))
		for _, tc := range []struct {
			mapping map[string]any
			want    string
		}{{nil, "critical"}, {map[string]any{"critical": "error"}, "error"}, {map[string]any{"critical": "P1"}, "critical"}} {
			_ = sendVia(t, core.ChannelPagerDuty, map[string]any{"integration_key": "k", "severity_map": tc.mapping}, downEvent("down"))
			got := jsonBody(t, p.sent[len(p.sent)-1])["payload"].(map[string]any)["severity"]
			if got != tc.want {
				t.Errorf("severity_map %v: severity = %v, want %s", tc.mapping, got, tc.want)
			}
		}
	})
	t.Run("ntfy priority_map", func(t *testing.T) {
		p := answerWith(t, always(200, "{}"))
		_ = sendVia(t, core.ChannelNtfy, map[string]any{"server": "https://1.1.1.1", "topic": "t"}, downEvent("down"))
		_ = sendVia(t, core.ChannelNtfy, map[string]any{"server": "https://1.1.1.1", "topic": "t",
			"priority_map": map[string]any{"critical": "low"}}, downEvent("down"))
		if a, b := p.sent[0].head.Get("Priority"), p.sent[1].head.Get("Priority"); a != "urgent" || b != "low" {
			t.Errorf("priorities = %q, %q; want urgent (default), low (mapped)", a, b)
		}
	})
	t.Run("email subject_template", func(t *testing.T) {
		port, data := fakeSMTP(t)
		event := downEvent("down")
		event.SoulName = "shop"
		if err := sendVia(t, core.ChannelEmail, map[string]any{"smtp_host": "127.0.0.1", "smtp_port": port,
			"from": "a@example.com", "to": []any{"b@example.com"},
			"subject_template": "[{{ .Severity }}] {{ .Soul.Name }} - {{ .Judgment.Status }}"}, event); err != nil {
			t.Fatal(err)
		}
		if msg := <-data; !strings.Contains(msg, "Subject: [critical] shop - dead\r\n") {
			t.Errorf("subject_template ignored:\n%s", msg[:200])
		}
	})
	t.Run("webhook template", func(t *testing.T) {
		p := answerWith(t, always(200, ""))
		doc := `{"severity":"{{ .Severity }}","soul":"{{ .Soul.Name }}","status":"{{ .Judgment.Status }}","text":"{{.Message}}"}`
		for _, key := range []string{"template", "body_template"} {
			_ = sendVia(t, core.ChannelWebHook, map[string]any{"url": "https://1.1.1.1/x", key: doc}, downEvent(`Get "https://a": refused`))
			got := jsonBody(t, p.sent[len(p.sent)-1])
			if got["soul"] != "Ödeme Şubesi" || got["status"] != "dead" || got["severity"] != "critical" || got["text"] != `Get "https://a": refused` {
				t.Errorf("%s: %v", key, got)
			}
		}
		_ = sendVia(t, core.ChannelWebHook, map[string]any{"url": "https://1.1.1.1/x", "template": `{{.SoulName}}: {{.Message}}`}, downEvent(`say "hi"`))
		if got := p.sent[len(p.sent)-1].body; got != `Ödeme Şubesi: say "hi"` {
			t.Errorf("control: plain text template = %q", got)
		}
	})
}
