package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// When the running server refuses to add or remove a node, its reason used to
// be thrown away: the command went on to the local storage, which the server
// has locked, and reported the lock.
func TestClusterCommandsReportTheServersRefusal(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		status, body := http.StatusConflict, `{"error":"clustering is not enabled on this node"}`
		switch os.Getenv("REFUSAL") {
		case "absent":
			status, body = http.StatusNotFound, `{"error":"node is not a cluster member"}`
		case "expired":
			status, body = http.StatusUnauthorized, `{"error":"unauthorized"}`
		case "accepted":
			status, body = http.StatusCreated, `{"node_id":"n2"}`
			if os.Getenv("COMMAND") == "banish" {
				status, body = http.StatusNoContent, ""
			}
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		u, _ := url.Parse(server.URL)
		t.Setenv("ANUBIS_HOST", u.Hostname())
		t.Setenv("ANUBIS_PORT", u.Port())
		t.Setenv("ANUBIS_API_TOKEN", "test-token")
		t.Setenv("ANUBIS_DATA_DIR", t.TempDir())
		lock, err := openLocalStorage() // the running server holds the data directory
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		os.Args = []string{"anubis", os.Getenv("COMMAND"), "10.0.0.2:7946"}
		main()
		return
	}

	for _, command := range []string{"summon", "banish"} {
		for refusal, want := range map[string]string{
			"standalone": "clustering is not enabled on this node",
			"absent":     "node is not a cluster member",
			"expired":    "anubis login",
			"accepted":   "via API", // control
		} {
			t.Run(command+"/"+refusal, func(t *testing.T) {
				// #nosec G204 -- the test binary itself
				cmd := exec.Command(os.Args[0], "-test.run=^TestClusterCommandsReportTheServersRefusal$")
				cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "COMMAND="+command, "REFUSAL="+refusal)
				out, err := cmd.CombinedOutput()
				if !strings.Contains(string(out), want) || strings.Contains(string(out), "opening storage") {
					t.Errorf("want %q, got:\n%s", want, out)
				}
				if failed := err != nil; failed != (refusal != "accepted") {
					t.Errorf("exit: %v", err)
				}
			})
		}
	}
}
