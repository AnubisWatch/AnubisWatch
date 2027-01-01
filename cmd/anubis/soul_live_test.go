package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

func TestWatchTarget(t *testing.T) {
	for _, tc := range []struct{ typ, target, wantType, wantTarget string }{
		{"", "https://example.com", "http", "https://example.com"},
		{"", "http://example.com:81/x", "http", "http://example.com:81/x"},
		{"", "example.org", "http", "https://example.org"},
		{"", "example.org:8080/health", "http", "https://example.org:8080/health"},
		{"http", "example.org:8443", "http", "https://example.org:8443"},
		{"", "127.0.0.1:22", "tcp", "127.0.0.1:22"},
		{"", "[::1]:22", "tcp", "[::1]:22"},
		{"", "tcp://db:5432", "tcp", "db:5432"},
		{"", "icmp://10.0.0.1", "icmp", "10.0.0.1"},
		{"", "wss://example.org/s", "websocket", "wss://example.org/s"},
		{"tls", "https://example.org", "tls", "example.org"},
		{"heartbeat", "nightly backup", "heartbeat", "nightly backup"},
	} {
		if typ, target := watchTarget(tc.typ, tc.target); typ != tc.wantType || target != tc.wantTarget {
			t.Errorf("watchTarget(%q, %q) = %q, %q; want %q, %q", tc.typ, tc.target, typ, target, tc.wantType, tc.wantTarget)
		}
	}
}

// fakeSoulServer keeps souls in memory and assigns IDs like the real server.
func fakeSoulServer(t *testing.T, souls map[string]*core.Soul) *httptest.Server {
	t.Helper()
	next := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v1/souls"), "/")
		var soul core.Soul
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			if err := json.NewDecoder(r.Body).Decode(&soul); err != nil {
				t.Error(err)
			}
			if soul.Target == "refuse" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"target must be a valid HTTP URL"}`)
				return
			}
		}
		switch r.Method {
		case http.MethodGet:
			list := []*core.Soul{}
			for _, s := range souls {
				list = append(list, s)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": list, "pagination": map[string]any{"has_more": false}})
		case http.MethodPost:
			next++
			soul.ID = fmt.Sprintf("new%d", next)
			souls[soul.ID] = &soul
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			soul.ID = id
			souls[id] = &soul
		case http.MethodDelete:
			delete(souls, id)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLoadSoulsIntoRunningServer(t *testing.T) {
	souls := map[string]*core.Soul{"a": {ID: "a", Name: "A", Target: "old"}, "b": {ID: "b", Name: "B", Target: "b"}}
	api := soulAPI{url: fakeSoulServer(t, souls).URL, token: "good"}
	file := func() []*core.Soul {
		return []*core.Soul{{Name: "A", Target: "new"}, {ID: "elsewhere", Name: "C", Target: "c"}}
	}

	if err := api.load(file(), false); err != nil {
		t.Fatal(err)
	}
	if len(souls) != 3 || souls["a"].Target != "old" || souls["new1"].Name != "C" {
		t.Fatalf("after add: %v", souls)
	}
	// Loading the same file again adds nothing.
	if err := api.load(file(), false); err != nil || len(souls) != 3 {
		t.Fatalf("second add: %v, %v", souls, err)
	}
	// A failed replace removes nothing.
	if err := api.load(append(file(), &core.Soul{Name: "D", Target: "refuse"}), true); err == nil || souls["b"] == nil {
		t.Fatalf("failed replace: %v, %v", souls, err)
	}
	if err := api.load(file(), true); err != nil {
		t.Fatal(err)
	}
	if len(souls) != 2 || souls["a"].Target != "new" || souls["new1"] == nil {
		t.Fatalf("replace must keep IDs and drop B: %v", souls)
	}
}

func TestRemoveSoulFromRunningServer(t *testing.T) {
	souls := map[string]*core.Soul{"a": {ID: "a", Name: "Same"}, "b": {ID: "b", Name: "Same"}, "c": {ID: "c", Name: "C"}}
	api := soulAPI{url: fakeSoulServer(t, souls).URL, token: "good"}
	if err := api.remove("Same"); err == nil || !strings.Contains(err.Error(), "use the ID of one") || len(souls) != 3 {
		t.Fatalf("ambiguous name: %v, %d souls left", err, len(souls))
	}
	if err := api.remove("nosuch"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown name: %v", err)
	}
	for _, arg := range []string{"C", "b"} {
		if err := api.remove(arg); err != nil {
			t.Fatal(err)
		}
	}
	if len(souls) != 1 || souls["a"] == nil {
		t.Fatalf("left: %v", souls)
	}
	api.token = "expired"
	if err := api.remove("a"); err == nil || !strings.Contains(err.Error(), "anubis login") {
		t.Fatalf("expired session: %v", err)
	}
}

func TestSoulCommandHelper(t *testing.T) {
	if os.Getenv("ANUBIS_SOUL_HELPER") == "" {
		t.Skip("run by TestSoulCommandsWithRunningServer")
	}
	testDataDir = ""
	t.Setenv("ANUBIS_DATA_DIR", os.Getenv("ANUBIS_SOUL_HELPER_DIR")) // TestMain replaced it
	os.Args = append([]string{"anubis"}, strings.Split(os.Getenv("ANUBIS_SOUL_HELPER"), "|")...)
	main()
	os.Exit(0)
}

// The commands opened the data directory, which a running server holds, and
// hid what the server had answered.
func TestSoulCommandsWithRunningServer(t *testing.T) {
	dir := shortTempDir(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := storage.NewEngine(core.StorageConfig{Path: dir}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	secret := &core.Soul{ID: "job", Name: "Job", Type: core.CheckHeartbeat, WorkspaceID: "default", Heartbeat: &core.HeartbeatConfig{Token: strings.Repeat("t", 32)}}
	if err := store.SaveSoul(t.Context(), secret); err != nil {
		t.Fatal(err)
	}
	stop, err := startControlSocket(dir, store, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	souls := map[string]*core.Soul{"a": {ID: "a", Name: "A", Target: "https://a.example"}}
	u, _ := url.Parse(fakeSoulServer(t, souls).URL)
	file := filepath.Join(dir, "new.json")
	if err := os.WriteFile(file, []byte(`[{"name":"B","type":"http","target":"https://b.example"}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(token, args string) string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSoulCommandHelper$")
		cmd.Env = append(os.Environ(), "ANUBIS_SOUL_HELPER="+args, "ANUBIS_SOUL_HELPER_DIR="+dir, "ANUBIS_API_TOKEN="+token,
			"ANUBIS_TOKEN_FILE="+filepath.Join(dir, "none"), "ANUBIS_HOST="+u.Hostname(), "ANUBIS_PORT="+u.Port())
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	for _, tc := range []struct{ token, args, want string }{
		{"", "souls|remove|A", "anubis login"},
		{"", "judge", "anubis login"},
		{"", "watch|example.org", "anubis login"},
		{"expired", "watch|example.org", "anubis login"},
		{"expired", "judge", "anubis login"},
		{"good", "watch|refuse|--type|tcp", "target must be a valid HTTP URL"},
		{"good", "watch|example.org|--type|htpp", "unknown --type"},
		{"good", "watch|example.org", "added successfully via API"},
		{"good", "souls|list", "example.org"},
		{"good", "souls|add|" + file, "Added 1 souls"},
		{"good", "souls|remove|A", "Soul removed: A"},
		{"", "souls|export", secret.Heartbeat.Token},
		{"", "souls|export|--format|yaml", "name: Job"},
		{"", "export|souls", secret.Heartbeat.Token},
	} {
		if out := run(tc.token, tc.args); !strings.Contains(out, tc.want) {
			t.Errorf("anubis %s (token %q): want %q in\n%s", tc.args, tc.token, tc.want, out)
		}
	}
	if len(souls) != 2 || souls["a"] != nil {
		t.Errorf("souls on the server: %v", souls)
	}
}
