package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

func TestVerdictAndJudgeEscapeJSONAndPaths(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		switch os.Getenv("HELPER_CMD") {
		case "test":
			os.Args = []string{"anubis", "verdict", "test", `ops"slack`}
			verdictTest()
		case "ack":
			os.Args = []string{"anubis", "verdict", "ack", "inc/1?x=2"}
			verdictAck()
		}
		return
	}

	var mu sync.Mutex
	var gotBody []byte
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/channels" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotPath = r.URL.EscapedPath()
		gotBody = body
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	baseEnv := append(os.Environ(),
		"GO_WANT_HELPER_PROCESS=1",
		"ANUBIS_HOST="+u.Hostname(),
		"ANUBIS_PORT="+u.Port(),
		"ANUBIS_API_TOKEN=test-token",
	)

	cmd := exec.Command(os.Args[0], "-test.run=TestVerdictAndJudgeEscapeJSONAndPaths")
	cmd.Env = append(append([]string(nil), baseEnv...), "HELPER_CMD=test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verdict test failed: %v\n%s", err, out)
	}
	mu.Lock()
	bodyCopy := append([]byte(nil), gotBody...)
	mu.Unlock()
	var payload struct {
		Channel string `json:"channel"`
	}
	if err := json.Unmarshal(bodyCopy, &payload); err != nil || payload.Channel != `ops"slack` {
		t.Fatalf("invalid/corrupt JSON body: err=%v channel=%q raw=%q", err, payload.Channel, string(bodyCopy))
	}

	mu.Lock()
	gotPath = ""
	mu.Unlock()
	cmd = exec.Command(os.Args[0], "-test.run=TestVerdictAndJudgeEscapeJSONAndPaths")
	cmd.Env = append(append([]string(nil), baseEnv...), "HELPER_CMD=ack")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verdict ack failed: %v\n%s", err, out)
	}
	mu.Lock()
	pathCopy := gotPath
	mu.Unlock()
	if !strings.Contains(pathCopy, "/api/v1/incidents/inc%2F1%3Fx=2/acknowledge") {
		t.Fatalf("incident ID was not path-escaped: %q", pathCopy)
	}
}
