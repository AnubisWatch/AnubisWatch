package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func loadConfigText(t *testing.T, name, text string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadConfig(path)
}

// docs/CONFIGURATION.md: enabled defaults to true. An omitted key read as
// false, and a cluster never checked such a monitor.
func TestConfigSoulsAndJourneysAreEnabledByDefault(t *testing.T) {
	for name, text := range map[string]string{
		"c.yaml": `
souls:
  - {name: a, type: tcp, target: "h:1", tcp: {}}
  - {name: b, type: tcp, target: "h:1", tcp: {}, enabled: false}
  - {name: c, type: tcp, target: "h:1", tcp: {}, enabled: true}
journeys:
  - {name: a, steps: [{name: s, target: "http://h/"}]}
  - {name: b, enabled: false, steps: [{name: s, target: "http://h/"}]}
`,
		"c.json": `{"souls":[
  {"name":"a","type":"tcp","target":"h:1","tcp":{}},
  {"name":"b","type":"tcp","target":"h:1","tcp":{},"enabled":false},
  {"name":"c","type":"tcp","target":"h:1","tcp":{},"enabled":true}],
 "journeys":[
	{"name":"a","steps":[{"name":"s","target":"http://h/"}]},
  {"name":"b","enabled":false,"steps":[{"name":"s","target":"http://h/"}]}]}`,
	} {
		cfg, err := loadConfigText(t, name, text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var souls, journeys []bool
		for _, s := range cfg.Souls {
			souls = append(souls, s.Enabled)
		}
		for _, j := range cfg.Journeys {
			journeys = append(journeys, j.Enabled)
		}
		if !slices.Equal(souls, []bool{true, false, true}) || !slices.Equal(journeys, []bool{true, false}) {
			t.Errorf("%s: souls enabled %v, journeys enabled %v", name, souls, journeys)
		}
	}
}

// The documented defaults (method GET, record type A) were refused as missing.
func TestConfigSoulsGetTheDocumentedProtocolDefaults(t *testing.T) {
	cfg, err := loadConfigText(t, "c.yaml", `
souls:
  - {name: web, type: http, target: "https://h/"}
  - {name: api, type: http, target: "https://h/", http: {body_contains: ok, valid_status: [204]}}
  - {name: dns, type: dns, target: "example.com", dns: {expected: ["192.0.2.1"]}}
  - {name: port, type: tcp, target: "h:1"}
`)
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Souls[0].HTTP; h == nil || h.Method != "GET" || !slices.Equal(h.ValidStatus, []int{200}) {
		t.Errorf("web: %+v", h)
	}
	if h := cfg.Souls[1].HTTP; h.Method != "GET" || h.BodyContains != "ok" || !slices.Equal(h.ValidStatus, []int{204}) {
		t.Errorf("api: %+v", h)
	}
	if d := cfg.Souls[2].DNS; d.RecordType != "A" || len(d.Expected) != 1 {
		t.Errorf("dns: %+v", d)
	}
	// Mistakes are still refused, and a token is never made up: it would
	// change on every start.
	for text, want := range map[string]string{
		`{name: x, type: http, target: "https://h/", http: {method: FETCH}}`: "http.method",
		`{name: x, type: heartbeat}`:                                         "heartbeat",
	} {
		if _, err := loadConfigText(t, "c.yaml", "souls:\n  - "+text+"\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", text, err, want)
		}
	}
}
