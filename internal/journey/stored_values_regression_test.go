package journey

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Values a journey reads, such as a session token, are masked wherever a run is
// shown, but were written in clear text, twice, into every saved run, and with
// it into the cluster log and into backups.
func TestSavedRunHoldsNoCapturedValues(t *testing.T) {
	const token = "live-session-token"
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/me" {
			sent = r.Header.Get("Authorization")
			return
		}
		_, _ = w.Write([]byte(`{"token":"` + token + `"}`))
	}))
	defer srv.Close()

	e := NewExecutor(nil, newTestLogger())
	var saved []byte
	e.SetRunSaver(func(_ context.Context, run *core.JourneyRun) (err error) {
		saved, err = json.Marshal(run)
		return err
	})
	run, err := e.RunOnce(context.Background(), &core.JourneyConfig{
		ID: "login", WorkspaceID: "default", Name: "Login",
		Variables: map[string]string{"password": "default-password", "empty": ""},
		Steps: []core.JourneyStep{
			{Name: "sign in", Type: core.CheckHTTP, Target: srv.URL, HTTP: &core.HTTPConfig{Method: "GET"},
				Extract: map[string]core.ExtractionRule{"token": {From: "body", Path: "$.token"}}},
			{Name: "profile", Type: core.CheckHTTP, Target: srv.URL + "/me",
				HTTP: &core.HTTPConfig{Method: "GET", Headers: map[string]string{"Authorization": "Bearer ${token}"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Control: the journey itself works with the real value.
	if run.Status != core.SoulAlive || sent != "Bearer "+token || run.Variables["token"] != token {
		t.Fatalf("control: status %s, sent %q, variables %v", run.Status, sent, run.Variables)
	}
	for _, secret := range []string{token, "default-password"} {
		if n := strings.Count(string(saved), secret); n != 0 {
			t.Errorf("EXPECTED: %q not in the saved run ACTUAL: %d times in %s", secret, n, saved)
		}
	}
	var stored core.JourneyRun
	if err := json.Unmarshal(saved, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored.Steps[0].Extracted["token"]; !ok || stored.ID != run.ID || len(stored.Steps) != 2 {
		t.Errorf("the saved run lost which values were read: %s", saved)
	}
	if v, ok := stored.Variables["empty"]; !ok || v != "" {
		t.Errorf("an empty variable should stay visible as empty: %v", stored.Variables)
	}
}
