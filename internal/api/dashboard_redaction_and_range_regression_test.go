package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestQuerySoulsListRedactsSecretsAndParseTimeRangeRejectsNonPositive(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(nil, &core.Soul{
		ID:          "soul-secret",
		WorkspaceID: "default",
		Name:        "Secret API",
		Type:        core.CheckHTTP,
		Target:      "https://user:pass123@example.com/api?token=tok123",
		HTTP: &core.HTTPConfig{
			Method:  "GET",
			Headers: map[string]string{"Authorization": "Bearer super-secret-token"},
			Body:    `{"api_key":"body-secret"}`,
		},
		SMTP: &core.SMTPConfig{
			Auth: &core.AuthCreds{Username: "u", Password: "smtp-password-secret"},
		},
	})
	srv := NewRESTServer(core.ServerConfig{}, core.AuthConfig{}, store, nil, nil, nil, nil, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	res, err := srv.querySouls(core.WidgetQuery{Metric: "list"}, "default")
	if err != nil {
		t.Fatalf("querySouls failed: %v", err)
	}
	souls, ok := res.([]*core.Soul)
	if !ok || len(souls) != 1 {
		t.Fatalf("expected []*core.Soul of len 1, got %T", res)
	}
	raw, _ := json.Marshal(souls)
	body := string(raw)
	for _, secret := range []string{"super-secret-token", "pass123", "tok123", "body-secret", "smtp-password-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("secret %q leaked in querySouls(list): %s", secret, body)
		}
	}

	// Original stored soul must not be mutated.
	orig, _ := store.GetSoulNoCtx("soul-secret")
	if orig.HTTP.Headers["Authorization"] != "Bearer super-secret-token" {
		t.Fatalf("stored soul was mutated by redaction: %+v", orig.HTTP.Headers)
	}

	for _, bad := range []string{"-5h", "0h", "-1d", "0w"} {
		if got := parseTimeRange(bad); got != 24*time.Hour {
			t.Fatalf("parseTimeRange(%q) = %v, want 24h", bad, got)
		}
	}
}
