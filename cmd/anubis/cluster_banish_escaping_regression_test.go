package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"sync"
	"testing"
)

func TestBanishNodePathEscapesNodeID(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		os.Args = []string{"anubis", "banish", "node/1?x=2"}
		banishNode()
		return
	}

	var mu sync.Mutex
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.EscapedPath()
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	cmd := exec.Command(os.Args[0], "-test.run=TestBanishNodePathEscapesNodeID")
	cmd.Env = append(os.Environ(),
		"GO_WANT_HELPER_PROCESS=1",
		"ANUBIS_HOST="+u.Hostname(),
		"ANUBIS_PORT="+u.Port(),
		"ANUBIS_API_TOKEN=test-token",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("banish failed: %v\n%s", err, out)
	}
	mu.Lock()
	path := gotPath
	mu.Unlock()
	if path != "/api/v1/cluster/nodes/node%2F1%3Fx=2" {
		t.Fatalf("nodeID was not path-escaped: got %q", path)
	}
}
