package probe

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

func judgeHTTP(t *testing.T, target string, cfg core.HTTPConfig) *core.Judgment {
	t.Helper()
	if cfg.Method == "" {
		cfg.Method = "GET"
	}
	if cfg.ValidStatus == nil {
		cfg.ValidStatus = []int{200}
	}
	soul := &core.Soul{ID: "http", Name: "http", Type: core.CheckHTTP, Target: target,
		Timeout: core.Duration{Duration: 5 * time.Second}, HTTP: &cfg}
	if err := NewHTTPChecker().Validate(soul); err != nil {
		t.Fatal(err)
	}
	j, err := NewHTTPChecker().Judge(context.Background(), soul)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func serveHTTP(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// net/http takes the Host line from Request.Host and drops a Host header, so a
// check of a virtual host by address silently asked for the wrong site.
func TestHTTPHostHeaderSelectsTheVirtualHost(t *testing.T) {
	url := serveHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "shop.example" || r.Header.Get("X-Control") != "yes" {
			http.Error(w, "unknown site "+r.Host, http.StatusNotFound)
		}
	})
	for _, name := range []string{"Host", "host"} {
		j := judgeHTTP(t, url, core.HTTPConfig{Headers: map[string]string{name: "shop.example", "X-Control": "yes"}})
		wantStatus(t, j, core.SoulAlive)
	}
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{Headers: map[string]string{"Host": "other.example", "X-Control": "yes"}}), core.SoulDead)
}

// A large answer only matters to a check that looks at the body.
func TestHTTPLargeBodyWithoutBodyAssertions(t *testing.T) {
	url := serveHTTP(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "marker"+strings.Repeat("x", maxReadSize))
	})
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{}), core.SoulAlive)
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{BodyContains: "marker"}), core.SoulAlive)
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{BodyContains: "absent"}), core.SoulDead)
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{JSONSchema: `{"type":"object"}`}), core.SoulDead)
}

func TestHTTPJSONSchemaAnnotationsAreNotConstraints(t *testing.T) {
	url := serveHTTP(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"status":"ok"}`) })
	schema := func(status string) string {
		return `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"https://x.test/s","title":"Health",
		"type":"object","required":["status"],"properties":{"status":{"type":"string","description":"state","enum":["` + status + `"]}}}`
	}
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{JSONSchema: schema("ok")}), core.SoulAlive)
	wantStatus(t, judgeHTTP(t, url, core.HTTPConfig{JSONSchema: schema("bad")}), core.SoulDead)

	j := judgeHTTP(t, url, core.HTTPConfig{JSONSchema: `{"type":"object","properties":{"status":{"minLength":1}}}`})
	wantStatus(t, j, core.SoulDead)
	if !strings.Contains(j.Message, "minLength") {
		t.Errorf("message %q does not name the unsupported keyword", j.Message)
	}
}

func TestHTTPJSONPathReadsArrays(t *testing.T) {
	url := serveHTTP(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"nodes":[{"state":"up"},{"state":"down"}],"0":"zero"}`)
	})
	for path, want := range map[string]core.SoulStatus{
		"$.nodes[0].state": core.SoulAlive, "$.nodes.0.state": core.SoulAlive, "$.0": core.SoulDead,
		"$.nodes[1].state": core.SoulDead, "$.nodes[2].state": core.SoulDead,
	} {
		if j := judgeHTTP(t, url, core.HTTPConfig{JSONPath: map[string]string{path: "up"}}); j.Status != want {
			t.Errorf("%s: status = %s (%s), want %s", path, j.Status, j.Message, want)
		}
	}
}

func TestHTTPInvalidBodyRegexIsAConfigError(t *testing.T) {
	soul := &core.Soul{ID: "re", Type: core.CheckHTTP, Target: "http://127.0.0.1/", HTTP: &core.HTTPConfig{BodyRegex: `status: (ok`}}
	if err := NewHTTPChecker().Validate(soul); err == nil || !strings.Contains(err.Error(), "body_regex") {
		t.Errorf("invalid pattern: err = %v, want a body_regex error", err)
	}
	soul.HTTP.BodyRegex = `status: (ok)`
	if err := NewHTTPChecker().Validate(soul); err != nil {
		t.Errorf("valid pattern: %v", err)
	}
}
