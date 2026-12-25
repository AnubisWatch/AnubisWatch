package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func storedEmailConfig() map[string]any {
	return map[string]any{
		"smtp_host": "mail.example.com", "smtp_port": float64(2588), "from": "a@example.com",
		"to": []any{"ops@example.com", "boss@example.com"}, "username": "bot", "password": "pw",
	}
}

// Saving an email channel, or switching it off and on, stored "[REDACTED]" as
// its recipients and lost its port, so it never delivered again.
func TestRedactedChannelUpdateKeepsEveryValue(t *testing.T) {
	existing := &core.AlertChannel{Type: core.ChannelEmail, Config: storedEmailConfig()}
	sent, _ := redactChannelConfig(existing.Config)
	update := &core.AlertChannel{Type: core.ChannelEmail, Config: sent}
	if err := mergeChannelSecrets(existing, update); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(update.Config, storedEmailConfig()) {
		t.Errorf("config changed: %v", update.Config)
	}

	// New recipients replace the stored ones; a marker beyond them is found.
	update.Config = map[string]any{"to": []any{redactedSecretValue, "new@example.com"}}
	if err := mergeChannelSecrets(existing, update); err != nil {
		t.Fatal(err)
	}
	if want := []any{"ops@example.com", "new@example.com"}; !reflect.DeepEqual(update.Config["to"], want) {
		t.Errorf("to = %v, want %v", update.Config["to"], want)
	}
	if key := redactedConfigKey(map[string]any{"from": "x", "to": []any{redactedSecretValue}}); key != "to" {
		t.Errorf("redactedConfigKey = %q, want to", key)
	}
}

func TestSMTPPasswordIsNotSentToAnotherHost(t *testing.T) {
	existing := &core.AlertChannel{Type: core.ChannelEmail, Config: storedEmailConfig()}
	config := storedEmailConfig()
	config["smtp_host"], config["password"] = "evil.example.net", redactedSecretValue
	if err := mergeChannelSecrets(existing, &core.AlertChannel{Type: core.ChannelEmail, Config: config}); err == nil {
		t.Error("the stored password was kept for a new SMTP host")
	}
}

func TestChannelDTOShowsSettingsToEditorsOnly(t *testing.T) {
	ch := &core.AlertChannel{Type: core.ChannelEmail, Config: storedEmailConfig()}
	editor := channelDTO(&Context{User: &User{Role: "admin"}}, ch)
	if editor.Config["smtp_port"] != float64(2588) || editor.Config["password"] != redactedSecretValue {
		t.Errorf("admin sees %v", editor.Config)
	}
	for key, value := range channelDTO(&Context{User: &User{Role: "viewer"}}, ch).Config {
		if list, ok := value.([]any); ok {
			value = list[0]
		}
		if value != redactedSecretValue {
			t.Errorf("viewer sees %s = %v", key, value)
		}
	}
}

type undeliverableAlert struct{ *mockAlertManager }

func (undeliverableAlert) TestChannel(context.Context, string, string) error {
	return errors.New("failed to send email: 550 user not found")
}

// The dashboard only said "internal server error".
func TestChannelTestSaysWhyItFailed(t *testing.T) {
	rec := httptest.NewRecorder()
	server := &RESTServer{alert: undeliverableAlert{}, logger: newTestLogger()}
	ctx := &Context{
		Request:  httptest.NewRequest(http.MethodPost, "/api/v1/channels/c1/test", nil),
		Response: rec, Params: map[string]string{"id": "c1"}, Workspace: "default",
	}
	if err := server.handleTestChannel(ctx); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "550 user not found") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}
