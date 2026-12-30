package journey

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestJourneySignInFlowAndFailureReasons(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/login" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"data":{"tokens":[{"id":"s3cret"}]}}`)
		case r.URL.Path == "/me" && r.Header.Get("Authorization") == "Bearer s3cret":
			_, _ = io.WriteString(w, `{"name":"Ali"}`)
		case r.URL.Path == "/me":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	status := func(operator, code string) []core.Assertion {
		return []core.Assertion{{Type: "status_code", Operator: operator, Expected: code}}
	}
	login := func(path string) core.JourneyStep {
		return core.JourneyStep{Name: "login", Type: core.CheckHTTP, Target: srv.URL + "/login",
			HTTP:       &core.HTTPConfig{Method: "POST", ValidStatus: []int{200}},
			Extract:    map[string]core.ExtractionRule{"token": {From: "body", Path: path}},
			Assertions: status("equals", "201")}
	}
	me := func(assertions ...core.Assertion) core.JourneyStep {
		return core.JourneyStep{Name: "me", Type: core.CheckHTTP, Target: srv.URL + "/me",
			HTTP:       &core.HTTPConfig{Method: "GET", Headers: map[string]string{"Authorization": "Bearer ${token}"}},
			Assertions: assertions}
	}
	page := func(target string, assertions ...core.Assertion) core.JourneyStep {
		return core.JourneyStep{Name: "page", Type: core.CheckHTTP, Target: target, Assertions: assertions}
	}
	name := core.Assertion{Type: "json_path", Target: "name", Operator: "equals", Expected: "Ali"}

	for _, tc := range []struct {
		title string
		steps []core.JourneyStep
		want  core.SoulStatus
		says  string // in the last step's message
	}{
		{"plain path", []core.JourneyStep{login("data.tokens[0].id"), me(name)}, core.SoulAlive, ""},
		{"rooted path", []core.JourneyStep{login("$.data.tokens.0.id"), me(name)}, core.SoulAlive, ""},
		{"value not found", []core.JourneyStep{login("data.tokens[1].id"), me(name)}, core.SoulDead, `${token} has no value: step "login"`},
		{"expects 404", []core.JourneyStep{page(srv.URL+"/x", status("equals", "404")...)}, core.SoulAlive, ""},
		{"404 without assertion", []core.JourneyStep{page(srv.URL + "/x")}, core.SoulDead, "404"},
		{"wrong status", []core.JourneyStep{page(srv.URL+"/x", status("equals", "200")...)}, core.SoulDead, "expected status code equals 200, got 404"},
		{"two fail", []core.JourneyStep{page(srv.URL+"/x", append(status("equals", "200"), name)...)}, core.SoulDead, "(and 1 more)"},
		{"body lacks text", []core.JourneyStep{login("x"), page(srv.URL+"/x", append(status("equals", "404"),
			core.Assertion{Type: "body_contains", Operator: "not_contains", Expected: "Error"})...)}, core.SoulAlive, ""},
		{"unreachable", []core.JourneyStep{page("http://127.0.0.1:1/", status("equals", "200")...)}, core.SoulDead, "refused"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			db := newTestDB(t)
			defer db.Close()
			for i := range tc.steps {
				tc.steps[i].Timeout = core.Duration{Duration: 5 * time.Second}
			}
			run, err := NewExecutor(db, newTestLogger()).RunOnce(context.Background(),
				&core.JourneyConfig{ID: "j", WorkspaceID: "default", Steps: tc.steps})
			if err != nil {
				t.Fatal(err)
			}
			last := run.Steps[len(run.Steps)-1]
			if run.Status != tc.want || !strings.Contains(last.Message, tc.says) {
				t.Errorf("status %s, message %q; want %s, %q", run.Status, last.Message, tc.want, tc.says)
			}
		})
	}
}

// Run history is shown to read-only members, so a reason must not repeat a
// response value.
func TestAssertionFailureKeepsResponseValuesOut(t *testing.T) {
	for _, kind := range []string{"json_path", "header", "body_contains", "regex"} {
		msg := assertionFailure(core.Assertion{Type: kind, Target: "token", Operator: "equals", Expected: "x"}, "s3cret")
		if msg == "" || strings.Contains(msg, "s3cret") {
			t.Errorf("%s: %q", kind, msg)
		}
	}
}
