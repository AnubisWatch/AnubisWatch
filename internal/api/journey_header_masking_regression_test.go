package api

import (
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// "Bearer ${token}" came back masked, so adding a step to a sign-in journey
// asked for values that were never secret.
func TestJourneyHeadersWithoutSecretsStayReadable(t *testing.T) {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer ${token}",
		"X-Session":     "${session}",
		"X-Api-Key":     "k-123",
		"X-Mixed":       "k-123-${token}",
		"Cookie":        "Bearer abc",
	}
	j := &core.JourneyConfig{Steps: []core.JourneyStep{{HTTP: &core.HTTPConfig{Headers: headers, Body: `{"password":"x"}`}}}}
	got := RedactJourney(j).Steps[0].HTTP
	for _, name := range []string{"Content-Type", "Authorization", "X-Session"} {
		if got.Headers[name] != headers[name] {
			t.Errorf("%s = %q, want it readable", name, got.Headers[name])
		}
	}
	for _, name := range []string{"X-Api-Key", "X-Mixed", "Cookie"} {
		if got.Headers[name] != redactedSecretValue {
			t.Errorf("%s = %q, want it masked", name, got.Headers[name])
		}
	}
	if got.Body != redactedSecretValue {
		t.Errorf("body = %q, want it masked", got.Body)
	}
}
